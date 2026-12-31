//! `inspect`: the text of a document that why-hwp's own readers leave out
//! (headers, footers, notes, captions, hidden comments), the text that a
//! reader of the page cannot see, personal data, and text that reads like an
//! instruction to a program that processes the document.

use rhwp::document_core::queries::hidden_text::{HiddenTextFinding, HiddenTextOptions};
use rhwp::document_core::queries::injection_scan::{InjectionScanOptions, InjectionSignal};
use rhwp::document_core::queries::pii_scan::{detect_values, mask_value, PiiKind};
use rhwp::document_core::DocumentCore;
use rhwp::model::control::Control;
use rhwp::model::document::Document;
use rhwp::model::paragraph::Paragraph;
use rhwp::model::shape::{Caption, ShapeObject};
use serde_json::{json, Value};

use crate::args::Args;
use crate::Result;

/// How deep objects inside one another are followed.
const MAX_DEPTH: usize = 32;

/// Stands for each character of personal data that is not shown.
const MASK: char = '*';

pub fn run(args: &Args) -> Result<()> {
    args.only(&["in"])?;
    let input = args.one("in")?;
    let data = std::fs::read(input).map_err(|e| format!("read {input}: {e}"))?;
    let doc = DocumentCore::from_bytes(&data).map_err(|e| format!("open {input}: {e}"))?;
    let hidden = doc.detect_hidden_text(&HiddenTextOptions::default());
    let signals = doc.scan_injection(&InjectionScanOptions {
        include_fields: true,
        ..Default::default()
    });
    let notes = notes(doc.document());
    let mut personal = personal_in_body(doc.document());
    personal.extend(
        notes.iter().flat_map(|n| personal_in(&n["text"], &n["section"], &n["para"], &n["kind"])),
    );
    println!(
        "{}",
        json!({
            "notes": notes,
            "personal": personal,
            "hidden": hidden.hidden_text.iter().map(hidden_json).collect::<Vec<_>>(),
            "instructions": signals.iter().map(signal_json).collect::<Vec<_>>(),
        })
    );
    Ok(())
}

/// Personal data in the body, table cells and text boxes, however deep they
/// are nested. rhwp's scan_pii looks one level into tables and boxes only.
fn personal_in_body(doc: &Document) -> Vec<Value> {
    fn walk(p: &Paragraph, depth: usize, found: &mut dyn FnMut(&str)) {
        if depth > MAX_DEPTH {
            return;
        }
        found(&p.text);
        for control in &p.controls {
            each_inner(control, &mut |inner| inner.iter().for_each(|p| walk(p, depth + 1, found)));
        }
    }
    let mut out = Vec::new();
    for (section, sec) in doc.sections.iter().enumerate() {
        for (para, p) in sec.paragraphs.iter().enumerate() {
            walk(p, 0, &mut |text| {
                out.extend(personal_in(&json!(text), &json!(section), &json!(para), &json!("body")));
            });
        }
    }
    out
}

/// Personal data in a text. The value is masked: the report must not spread
/// what it warns of.
fn personal_in(text: &Value, section: &Value, para: &Value, scope: &Value) -> Vec<Value> {
    detect_values(text.as_str().unwrap_or_default(), &PiiKind::all())
        .into_iter()
        .map(|(kind, raw)| {
            json!({
                "kind": kind.as_str(),
                "section": section,
                "para": para,
                "scope": scope,
                "text": mask_value(&raw, MASK),
            })
        })
        .collect()
}

fn hidden_json(f: &HiddenTextFinding) -> Value {
    json!({
        "kind": f.kind,
        "section": f.section,
        "para": f.paragraph,
        "text": f.excerpt,
        "chars": f.char_count,
        "color": f.detail.text_color,
        "size_pt": f.detail.effective_pt,
    })
}

fn signal_json(s: &InjectionSignal) -> Value {
    json!({
        "kind": s.kind,
        "confidence": s.confidence,
        "section": s.section,
        "para": s.paragraph,
        "scope": s.scope,
        "text": s.excerpt,
        "matched": s.matched,
    })
}

/// The notes of every section in reading order, each under the top-level
/// paragraph that holds it.
fn notes(doc: &Document) -> Vec<Value> {
    let mut out = Vec::new();
    for (section, sec) in doc.sections.iter().enumerate() {
        for (para, p) in sec.paragraphs.iter().enumerate() {
            find_notes(p, 0, &mut |kind, text| {
                out.push(json!({ "kind": kind, "section": section, "para": para, "text": text }));
            });
        }
    }
    out
}

fn find_notes(p: &Paragraph, depth: usize, found: &mut dyn FnMut(&'static str, String)) {
    if depth > MAX_DEPTH {
        return;
    }
    for control in &p.controls {
        let note = match control {
            Control::Header(h) => Some(("header", &h.paragraphs)),
            Control::Footer(f) => Some(("footer", &f.paragraphs)),
            Control::Footnote(n) => Some(("footnote", &n.paragraphs)),
            Control::Endnote(n) => Some(("endnote", &n.paragraphs)),
            Control::HiddenComment(c) => Some(("comment", &c.paragraphs)),
            _ => None,
        };
        if let Some((kind, paragraphs)) = note {
            let mut lines = Vec::new();
            all_text(paragraphs, depth + 1, &mut lines);
            if !lines.is_empty() {
                found(kind, lines.join("\n"));
            }
            // Its captions and the notes in it are not part of its text.
            for p in paragraphs {
                find_notes(p, depth + 1, found);
            }
            continue;
        }
        if let Some(caption) = caption(control) {
            let mut lines = Vec::new();
            all_text(&caption.paragraphs, depth + 1, &mut lines);
            if !lines.is_empty() {
                found("caption", lines.join("\n"));
            }
            for p in &caption.paragraphs {
                find_notes(p, depth + 1, found);
            }
        }
        each_inner(control, &mut |inner| {
            for p in inner {
                find_notes(p, depth + 1, found);
            }
        });
    }
}

/// Every line with text in paragraphs, that of tables and text boxes in them
/// included.
fn all_text(paragraphs: &[Paragraph], depth: usize, lines: &mut Vec<String>) {
    if depth > MAX_DEPTH {
        return;
    }
    for p in paragraphs {
        let text = p.text.trim();
        if !text.is_empty() {
            lines.push(text.to_string());
        }
        for control in &p.controls {
            each_inner(control, &mut |inner| all_text(inner, depth + 1, lines));
        }
    }
}

fn caption(control: &Control) -> Option<&Caption> {
    match control {
        Control::Table(t) => t.caption.as_ref(),
        Control::Picture(p) => p.caption.as_ref(),
        Control::Equation(e) => e.caption.as_ref(),
        Control::Shape(s) => match s.as_ref() {
            ShapeObject::Group(g) => g.caption.as_ref(),
            ShapeObject::Picture(p) => p.caption.as_ref(),
            ShapeObject::Chart(c) => c.caption.as_ref(),
            ShapeObject::Ole(o) => o.caption.as_ref(),
            s => s.drawing().and_then(|d| d.caption.as_ref()),
        },
        _ => None,
    }
}

/// Calls f with the paragraphs of each cell of a table and of each text box
/// of a shape.
fn each_inner(control: &Control, f: &mut dyn FnMut(&[Paragraph])) {
    match control {
        Control::Table(t) => t.cells.iter().for_each(|c| f(&c.paragraphs)),
        Control::Shape(s) => each_text_box(s, 0, f),
        _ => {}
    }
}

fn each_text_box(shape: &ShapeObject, depth: usize, f: &mut dyn FnMut(&[Paragraph])) {
    if depth > MAX_DEPTH {
        return;
    }
    if let ShapeObject::Group(group) = shape {
        group.children.iter().for_each(|c| each_text_box(c, depth + 1, f));
    } else if let Some(text_box) = shape.drawing().and_then(|d| d.text_box.as_ref()) {
        f(&text_box.paragraphs);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use rhwp::model::control::HiddenComment;
    use rhwp::model::document::Section;
    use rhwp::model::footnote::Footnote;
    use rhwp::model::header_footer::Header;
    use rhwp::model::table::{Cell, Table};

    fn para(text: &str, controls: Vec<Control>) -> Paragraph {
        Paragraph { text: text.into(), controls, ..Default::default() }
    }

    fn table(paragraphs: Vec<Paragraph>) -> Control {
        let cell = Cell { paragraphs, ..Default::default() };
        Control::Table(Box::new(Table { cells: vec![cell], ..Default::default() }))
    }

    #[test]
    fn masks_personal_data_in_notes() {
        let found = personal_in(&json!("call 010-1234-5678"), &json!(1), &json!(4), &json!("footer"));
        assert_eq!(found.len(), 1);
        assert_eq!(found[0]["kind"], "phone");
        assert_eq!(found[0]["scope"], "footer");
        assert_eq!(found[0]["para"], 4);
        assert!(!found[0]["text"].as_str().unwrap().contains("1234"), "{}", found[0]);
    }

    #[test]
    fn finds_personal_data_in_nested_tables_once_each() {
        let inner = table(vec![para("010-1234-5678", vec![])]);
        let doc = Document {
            sections: vec![Section {
                paragraphs: vec![
                    para("a@example.com", vec![]),
                    para("", vec![table(vec![para("010-1234-5678", vec![inner])])]),
                ],
                ..Default::default()
            }],
            ..Default::default()
        };
        let found = personal_in_body(&doc);
        let at: Vec<_> = found.iter().map(|f| (f["para"].clone(), f["kind"].clone())).collect();
        assert_eq!(json!(at), json!([[0, "email"], [1, "phone"], [1, "phone"]]));
        assert!(!json!(found).to_string().contains("1234"));
    }

    #[test]
    fn finds_captions_and_notes_inside_notes() {
        let comment = Control::HiddenComment(Box::new(HiddenComment { paragraphs: vec![para("x", vec![])] }));
        let caption = Caption { paragraphs: vec![para("cap 010-1234-5678", vec![comment])], ..Default::default() };
        let cell = Cell { paragraphs: vec![para("cell", vec![])], ..Default::default() };
        let table = Table { cells: vec![cell], caption: Some(caption), ..Default::default() };
        let header = Control::Header(Box::new(Header {
            paragraphs: vec![para("head", vec![Control::Table(Box::new(table))])],
            ..Default::default()
        }));
        let doc = Document {
            sections: vec![Section { paragraphs: vec![para("body", vec![header])], ..Default::default() }],
            ..Default::default()
        };
        assert_eq!(
            json!(notes(&doc)),
            json!([
                { "kind": "header", "section": 0, "para": 0, "text": "head\ncell" },
                { "kind": "caption", "section": 0, "para": 0, "text": "cap 010-1234-5678" },
                { "kind": "comment", "section": 0, "para": 0, "text": "x" },
            ])
        );
    }

    #[test]
    fn finds_notes_and_the_text_in_their_tables() {
        let header = Control::Header(Box::new(Header {
            paragraphs: vec![para("", vec![table(vec![para("draft 3", vec![])])])],
            ..Default::default()
        }));
        let note = Control::Footnote(Box::new(Footnote {
            paragraphs: vec![para("see p. 2", vec![])],
            ..Default::default()
        }));
        let comment = Control::HiddenComment(Box::new(HiddenComment { paragraphs: vec![para("x", vec![])] }));
        let doc = Document {
            sections: vec![Section {
                paragraphs: vec![
                    para("body", vec![header]),
                    para("", vec![table(vec![para("cell", vec![note])]), comment]),
                ],
                ..Default::default()
            }],
            ..Default::default()
        };
        assert_eq!(
            json!(notes(&doc)),
            json!([
                { "kind": "header", "section": 0, "para": 0, "text": "draft 3" },
                { "kind": "footnote", "section": 0, "para": 1, "text": "see p. 2" },
                { "kind": "comment", "section": 0, "para": 1, "text": "x" },
            ])
        );
    }
}
