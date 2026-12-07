//! `pagemap`: what each page holds, as `render` lays the document out: the
//! body paragraphs, the table rows and, for a cell cut across pages, the cell
//! paragraphs shown on the page.

use rhwp::document_core::queries::rendering::page_map::{PageMapItem, PageMapPage};
use rhwp::document_core::DocumentCore;
use serde_json::{json, Value};

use crate::args::Args;
use crate::Result;

pub fn run(args: &Args) -> Result<()> {
    args.only(&["in"])?;
    let input = args.one("in")?;
    let data = std::fs::read(input).map_err(|e| format!("read {input}: {e}"))?;
    let mut doc = DocumentCore::from_bytes(&data).map_err(|e| format!("open {input}: {e}"))?;
    // The fonts change line and page breaks; set them up as render does.
    crate::convert::pdf_options(&mut doc, &data, input)?;
    let pages = doc.page_map().map_err(|e| format!("page map: {e}"))?;
    println!("{}", to_json(&pages));
    Ok(())
}

fn to_json(pages: &[PageMapPage]) -> Value {
    let pages: Vec<Value> = pages
        .iter()
        .map(|page| {
            let items: Vec<Value> = page.items.iter().map(item_json).collect();
            json!({ "page": page.page, "section": page.section, "items": items })
        })
        .collect();
    json!({ "pages": pages })
}

fn item_json(item: &PageMapItem) -> Value {
    match item {
        PageMapItem::Para {
            para,
            partial: false,
        } => json!({ "kind": "para", "para": para }),
        PageMapItem::Para {
            para,
            partial: true,
        } => json!({ "kind": "para", "para": para, "partial": true }),
        PageMapItem::Table {
            para,
            control,
            row_start,
            row_end,
            header_rows,
            cells,
        } => {
            let cells: Vec<Value> = cells
                .iter()
                .map(|cell| {
                    let mut value = json!({
                        "row": cell.row,
                        "col": cell.col,
                        "para_first": cell.para_first,
                        "para_last": cell.para_last,
                    });
                    if cell.empty {
                        value["empty"] = json!(true);
                    }
                    value
                })
                .collect();
            json!({
                "kind": "table",
                "para": para,
                "control": control,
                "row_start": row_start,
                "row_end": row_end,
                "header_rows": header_rows,
                "cells": cells,
            })
        }
        PageMapItem::Other { para } => json!({ "kind": "other", "para": para }),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use rhwp::document_core::queries::rendering::page_map::PageMapCell;

    #[test]
    fn writes_the_page_map_format() {
        let pages = vec![
            PageMapPage {
                page: 1,
                section: 0,
                items: vec![
                    PageMapItem::Para {
                        para: 0,
                        partial: false,
                    },
                    PageMapItem::Para {
                        para: 3,
                        partial: true,
                    },
                    PageMapItem::Table {
                        para: 4,
                        control: 0,
                        row_start: 0,
                        row_end: 12,
                        header_rows: 1,
                        cells: vec![
                            PageMapCell {
                                row: 11,
                                col: 3,
                                para_first: 0,
                                para_last: 5,
                                empty: false,
                            },
                            PageMapCell {
                                row: 11,
                                col: 4,
                                para_first: 0,
                                para_last: 0,
                                empty: true,
                            },
                        ],
                    },
                ],
            },
            PageMapPage {
                page: 2,
                section: 1,
                items: vec![PageMapItem::Other { para: 7 }],
            },
        ];
        let want = r#"{"pages":[{"items":[{"kind":"para","para":0},{"kind":"para","para":3,"partial":true},{"cells":[{"col":3,"para_first":0,"para_last":5,"row":11},{"col":4,"empty":true,"para_first":0,"para_last":0,"row":11}],"control":0,"header_rows":1,"kind":"table","para":4,"row_end":12,"row_start":0}],"page":1,"section":0},{"items":[{"kind":"other","para":7}],"page":2,"section":1}]}"#;
        assert_eq!(to_json(&pages).to_string(), want);
    }
}
