use crate::hb::set_digest::{hb_set_digest_ext, hb_set_digest_t};
use alloc::vec::Vec;
use std::sync::OnceLock;
use ttf_parser::gpos::PositioningSubtable;
use ttf_parser::gsub::SubstitutionSubtable;
use ttf_parser::opentype_layout::{Coverage, Lookup, LookupIndex};

#[allow(dead_code)]
pub mod lookup_flags {
    pub const RIGHT_TO_LEFT: u16 = 0x0001;
    pub const IGNORE_BASE_GLYPHS: u16 = 0x0002;
    pub const IGNORE_LIGATURES: u16 = 0x0004;
    pub const IGNORE_MARKS: u16 = 0x0008;
    pub const IGNORE_FLAGS: u16 = 0x000E;
    pub const USE_MARK_FILTERING_SET: u16 = 0x0010;
    pub const MARK_ATTACHMENT_TYPE_MASK: u16 = 0xFF00;
}

#[derive(Clone)]
pub struct PositioningTable<'a> {
    pub inner: ttf_parser::opentype_layout::LayoutTable<'a>,
    pub lookups: Vec<PositioningLookup<'a>>,
}

impl<'a> PositioningTable<'a> {
    pub fn new(inner: ttf_parser::opentype_layout::LayoutTable<'a>) -> Self {
        let lookups = inner.lookups.into_iter().map(PositioningLookup::new).collect();

        Self { inner, lookups }
    }
}

pub trait CoverageExt {
    fn collect(&self, set_digest: &mut hb_set_digest_t);
}

impl CoverageExt for Coverage<'_> {
    /// Collect this coverage table into a set digest.
    fn collect(&self, set_digest: &mut hb_set_digest_t) {
        match *self {
            Self::Format1 { glyphs } => {
                set_digest.add_array(glyphs);
            }
            Self::Format2 { records } => {
                for record in records {
                    set_digest.add_range(record.start, record.end);
                }
            }
        }
    }
}

#[derive(Clone)]
pub struct PositioningLookup<'a> {
    lookup: Lookup<'a>,
    // 'static stands for 'a, see `subtables`.
    subtables: OnceLock<Vec<PositioningSubtable<'static>>>,
    set_digest: OnceLock<hb_set_digest_t>,
    pub props: u32,
}

impl<'a> PositioningLookup<'a> {
    pub fn new(lookup: Lookup<'a>) -> Self {
        Self {
            lookup,
            subtables: OnceLock::new(),
            set_digest: OnceLock::new(),
            props: lookup_props(lookup),
        }
    }

    /// The subtables, read when first asked for. A font can have thousands of
    /// them, and reading them all takes longer than shaping a short text,
    /// which uses few of the lookups.
    pub fn subtables(&self) -> &[PositioningSubtable<'a>] {
        self.subtables.get_or_init(|| {
            let subtables: Vec<PositioningSubtable<'a>> = self.lookup.subtables.into_iter().collect();
            // SAFETY: only the lifetime changes. A OnceLock of a type with 'a
            // would make the font face invariant over 'a, which its users do
            // not allow for. The field is private and leaves this function
            // with 'a again, and `lookup` keeps the font data borrowed for 'a.
            unsafe {
                core::mem::transmute::<Vec<PositioningSubtable<'a>>, Vec<PositioningSubtable<'static>>>(subtables)
            }
        })
    }

    /// The digest of the glyphs the subtables cover, built when first asked for.
    pub fn digest(&self) -> &hb_set_digest_t {
        self.set_digest.get_or_init(|| {
            let mut set_digest = hb_set_digest_t::new();
            for subtable in self.subtables() {
                subtable.coverage().collect(&mut set_digest);
            }
            set_digest
        })
    }
}

#[derive(Clone)]
pub struct SubstitutionTable<'a> {
    pub inner: ttf_parser::opentype_layout::LayoutTable<'a>,
    pub lookups: Vec<SubstLookup<'a>>,
}

impl<'a> SubstitutionTable<'a> {
    pub fn new(inner: ttf_parser::opentype_layout::LayoutTable<'a>) -> Self {
        let lookups = inner.lookups.into_iter().map(SubstLookup::new).collect();

        Self { inner, lookups }
    }
}

#[derive(Clone)]
pub struct SubstLookup<'a> {
    lookup: Lookup<'a>,
    // 'static stands for 'a, see `subtables`.
    subtables: OnceLock<Vec<SubstitutionSubtable<'static>>>,
    set_digest: OnceLock<hb_set_digest_t>,
    pub props: u32,
}

impl<'a> SubstLookup<'a> {
    pub fn new(lookup: Lookup<'a>) -> Self {
        Self {
            lookup,
            subtables: OnceLock::new(),
            set_digest: OnceLock::new(),
            props: lookup_props(lookup),
        }
    }

    /// The subtables, read when first asked for. A font can have thousands of
    /// them, and reading them all takes longer than shaping a short text,
    /// which uses few of the lookups.
    pub fn subtables(&self) -> &[SubstitutionSubtable<'a>] {
        self.subtables.get_or_init(|| {
            let subtables: Vec<SubstitutionSubtable<'a>> = self.lookup.subtables.into_iter().collect();
            // SAFETY: only the lifetime changes. A OnceLock of a type with 'a
            // would make the font face invariant over 'a, which its users do
            // not allow for. The field is private and leaves this function
            // with 'a again, and `lookup` keeps the font data borrowed for 'a.
            unsafe {
                core::mem::transmute::<Vec<SubstitutionSubtable<'a>>, Vec<SubstitutionSubtable<'static>>>(subtables)
            }
        })
    }

    pub fn reverse(&self) -> bool {
        let subtables = self.subtables();
        !subtables.is_empty() && subtables.iter().all(|subtable| subtable.is_reverse())
    }

    /// The digest of the glyphs the subtables cover, built when first asked for.
    pub fn digest(&self) -> &hb_set_digest_t {
        self.set_digest.get_or_init(|| {
            let mut set_digest = hb_set_digest_t::new();
            for subtable in self.subtables() {
                subtable.coverage().collect(&mut set_digest);
            }
            set_digest
        })
    }
}

// lookup_props is a 32-bit integer where the lower 16-bit is LookupFlag and
// higher 16-bit is mark-filtering-set if the lookup uses one.
// Not to be confused with glyph_props which is very similar. */
fn lookup_props(lookup: Lookup) -> u32 {
    let mut props = u32::from(lookup.flags.0);
    if let Some(set) = lookup.mark_filtering_set {
        props |= u32::from(set) << 16;
    }
    props
}
