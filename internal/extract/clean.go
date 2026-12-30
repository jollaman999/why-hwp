package extract

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/jollaman999/why-hwp/internal/xmldepth"
)

const (
	containerXML = "META-INF/container.xml"
	containerRDF = "META-INF/container.rdf"
	previewDir   = "Preview/"
	previewText  = "Preview/PrvText.txt"
	chartDir     = "Chart/"
	masterPrefix = "Contents/masterpage"
	memoLinks    = "Contents/memoExtended.xml"
	scriptDir    = "Scripts/"
	historyDir   = "DocHistory/"
	// engineMarks starts the names of the empty marker parts the built-in
	// engine adds to what it converts and reads back for the layout.
	engineMarks = "META-INF/rhwp-"
)

// emptyPreview is the preview text of an empty document, as Hancom Office
// and the built-in engine write it.
const emptyPreview = "\r\n"

// AfterEdit takes out of an edited package what only the text and objects
// the edit removed explain. parts holds the edited parts by name and gets
// the ones changed here. It returns the names of the parts to leave out.
//
// The preview text is emptied and the preview picture left out: both show
// the document as it was, and Hancom Office writes them anew when it saves.
// A BinData or Chart part the original refers to and the edited document
// does not goes with its list entries. A title that was text of the
// document, as the one Hancom Office takes from the first line is, is
// emptied when that text is gone.
func AfterEdit(zr *zip.Reader, parts map[string][]byte) (map[string]bool, error) {
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	removed := map[string]bool{}
	resetPreview(files, parts, removed)
	if _, _, err := pruneData(zr, files, parts, removed, false); err != nil {
		return nil, fmt.Errorf("binary data: %w", err)
	}
	if err := cleanMetadata(files, parts, removed, false); err != nil {
		return nil, fmt.Errorf("%s: %w", hpfName, err)
	}
	if err := fixLists(files, parts, removed, nil); err != nil {
		return nil, err
	}
	return removed, nil
}

// cleanCut takes out of a cut package every part and entry that is not
// known to belong to what is kept, as it can hold what was cut. names are
// the section parts of the original; parts holds the cut ones that stay.
func cleanCut(zr *zip.Reader, files map[string]*zip.File, names []string, parts map[string][]byte, removed map[string]bool, rename map[string]string, res *Result) error {
	resetPreview(files, parts, removed)
	if err := dropParts(files, names, parts, removed, res); err != nil {
		return err
	}
	if err := cleanTracks(files, parts, removed); err != nil {
		return fmt.Errorf("tracked changes: %w", err)
	}
	if err := cleanFills(files, parts, removed); err != nil {
		return fmt.Errorf("%s: %w", headerName, err)
	}
	if err := cleanMemoLinks(files, names, parts, removed); err != nil {
		return fmt.Errorf("%s: %w", memoLinks, err)
	}
	var err error
	if res.BinFiles, res.BinBytes, err = pruneData(zr, files, parts, removed, true); err != nil {
		return fmt.Errorf("binary data: %w", err)
	}
	if err := cleanMetadata(files, parts, removed, true); err != nil {
		return fmt.Errorf("%s: %w", hpfName, err)
	}
	return fixLists(files, parts, removed, rename)
}

// current returns a part as it will be written.
func current(files map[string]*zip.File, parts map[string][]byte, name string) ([]byte, error) {
	if b, ok := parts[name]; ok {
		return b, nil
	}
	return readFile(files, name)
}

// resetPreview empties the preview text and leaves the other preview parts
// out.
func resetPreview(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool) {
	for name := range files {
		switch {
		case name == previewText:
			parts[name] = []byte(emptyPreview)
		case strings.HasPrefix(name, previewDir):
			removed[name] = true
		}
	}
}

// dropParts marks as removed the parts that are not of a kind known to
// hold nothing of the cut content: the document history, sections and
// other parts content.hpf does not list, and master pages no kept section
// uses. BinData and Chart parts are left to pruneData.
func dropParts(files map[string]*zip.File, names []string, parts map[string][]byte, removed map[string]bool, res *Result) error {
	hpf, err := current(files, parts, hpfName)
	if err != nil {
		return err
	}
	root, err := parseTree(hpf)
	if err != nil {
		return err
	}
	ids := map[string]string{} // manifest id by part name
	root.walk(func(n *node) bool {
		if n.name == "item" {
			ids[n.get("href")] = n.get("id")
		}
		return true
	})
	section := map[string]bool{}
	masters := map[string]bool{} // ids of the master pages the kept sections name
	for _, name := range names {
		section[name] = true
		if removed[name] {
			continue
		}
		sec, err := parseTree(parts[name])
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		sec.walk(func(n *node) bool {
			if n.name == "masterPage" {
				masters[n.get("idRef")] = true
			}
			return true
		})
	}
	for name := range files {
		id, listed := ids[name]
		var keep bool
		switch {
		case removed[name], strings.HasPrefix(name, binPrefix), strings.HasPrefix(name, chartDir):
			continue
		case name == "mimetype", name == "version.xml", name == "settings.xml", name == headerName, name == hpfName,
			name == containerXML, name == containerRDF, name == odfManifest, name == previewText,
			strings.HasPrefix(name, engineMarks):
			keep = true
		case isSection(name):
			keep = section[name]
		case strings.HasPrefix(name, masterPrefix):
			keep = listed && masters[id]
		case name == memoLinks, strings.HasPrefix(name, scriptDir):
			keep = listed
		}
		if !keep {
			removed[name] = true
			if !strings.HasSuffix(name, "/") {
				res.Parts++
			}
		}
	}
	return nil
}

// bodyParts returns the kept parts that hold body content: the sections
// and the master pages.
func bodyParts(files map[string]*zip.File, removed map[string]bool) []string {
	var out []string
	for name := range files {
		if !removed[name] && (isSection(name) || strings.HasPrefix(name, masterPrefix)) {
			out = append(out, name)
		}
	}
	return out
}

// changeRefs are the attributes that name a tracked change of header.xml:
// those of the marks around text, of a run and of a paragraph.
var changeRefs = []string{"TcId", "charTcId", "paraTcId"}

// cleanTracks drops the tracked changes that nothing kept refers to from
// the list in header.xml, and the authors only they name. The ones left
// are numbered from 1 again, as Hancom Office numbers them.
func cleanTracks(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool) error {
	header, err := current(files, parts, headerName)
	if err != nil {
		return err
	}
	hroot, err := parseTree(header)
	if err != nil {
		return err
	}
	var changes, authors []*node
	hroot.walk(func(n *node) bool {
		switch n.name {
		case "trackChange":
			changes = append(changes, n)
		case "trackChangeAuthor":
			authors = append(authors, n)
		}
		return true
	})
	if len(changes)+len(authors) == 0 {
		return nil
	}
	bodies := map[string]*node{}
	used := map[string]bool{}
	for _, name := range bodyParts(files, removed) {
		raw, err := current(files, parts, name)
		if err != nil {
			return err
		}
		root, err := parseTree(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		bodies[name] = root
		root.walk(func(n *node) bool {
			for _, a := range changeRefs {
				if v := n.get(a); v != "" {
					used[v] = true
				}
			}
			return true
		})
	}
	newID, cut := cleanList(changes, used)
	usedAu := map[string]bool{}
	for _, c := range changes {
		if c.kept() {
			usedAu[c.get("authorID")] = true
		}
	}
	newAu, cutAu := cleanList(authors, usedAu)
	if !cut && !cutAu {
		return nil
	}
	for _, c := range changes {
		if v := newAu[c.get("authorID")]; c.kept() && v != "" {
			c.setAttr("authorID", v)
		}
	}
	parts[headerName] = render(header, hroot)
	for name, root := range bodies {
		root.walk(func(n *node) bool {
			for _, a := range changeRefs {
				if v := newID[n.get(a)]; v != "" {
					n.setAttr(a, v)
				}
			}
			return true
		})
		if !root.touched {
			continue
		}
		raw, err := current(files, parts, name)
		if err != nil {
			return err
		}
		parts[name] = render(raw, root)
	}
	return nil
}

// cleanList removes from a header.xml list the items whose id is not in
// used, and the list itself when none is left. It numbers the rest from 1
// and returns the new number of each old one, and whether it removed any.
// When used has an id the list does not, the rest keep their numbers, so
// that no new number meets it.
func cleanList(items []*node, used map[string]bool) (map[string]string, bool) {
	known := map[string]bool{}
	cut := false
	for _, n := range items {
		id := n.get("id")
		known[id] = true
		if !used[id] {
			n.remove()
			cut = true
		}
	}
	if !cut {
		return nil, false
	}
	renumber := true
	for id := range used {
		renumber = renumber && known[id]
	}
	newID := map[string]string{}
	left := map[*node]int{}
	k := 0
	for _, n := range items {
		if _, ok := left[n.parent]; !ok {
			left[n.parent] = 0
		}
		if !n.kept() {
			continue
		}
		left[n.parent]++
		k++
		if renumber {
			newID[n.get("id")] = strconv.Itoa(k)
			n.setAttr("id", strconv.Itoa(k))
		}
	}
	for list, n := range left {
		if n == 0 {
			list.remove()
		} else {
			list.setAttr("itemCnt", strconv.Itoa(n))
		}
	}
	return newID, true
}

// cleanFills takes the picture fill out of the border fills of header.xml
// that nothing kept uses, such as the background of a cut table, so that
// the picture goes too. The border fill stays, as the others are named by
// their number.
func cleanFills(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool) error {
	header, err := current(files, parts, headerName)
	if err != nil {
		return err
	}
	hroot, err := parseTree(header)
	if err != nil {
		return err
	}
	fills := map[string]*node{} // fillBrush with a picture, by border fill id
	hroot.walk(func(n *node) bool {
		if n.name != "borderFill" {
			return true
		}
		if fb := n.child("fillBrush"); fb != nil && fb.child("imgBrush") != nil {
			fills[n.get("id")] = fb
		}
		return false
	})
	if len(fills) == 0 {
		return nil
	}
	used := map[string]bool{}
	collect := func(n *node) bool {
		for _, a := range n.attr {
			if strings.EqualFold(a.Name.Local, "borderFillIDRef") {
				used[a.Value] = true
			}
		}
		return true
	}
	hroot.walk(collect)
	for _, name := range bodyParts(files, removed) {
		raw, err := current(files, parts, name)
		if err != nil {
			return err
		}
		root, err := parseTree(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		root.walk(collect)
	}
	for id, fb := range fills {
		if !used[id] {
			fb.remove()
		}
	}
	if hroot.touched {
		parts[headerName] = render(header, hroot)
	}
	return nil
}

// cleanMemoLinks drops from the list of memo replies those whose memo or
// parent memo was cut, and the part when none is left.
func cleanMemoLinks(files map[string]*zip.File, names []string, parts map[string][]byte, removed map[string]bool) error {
	if files[memoLinks] == nil || removed[memoLinks] {
		return nil
	}
	raw, err := current(files, parts, memoLinks)
	if err != nil {
		return err
	}
	root, err := parseTree(raw)
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, name := range names {
		if removed[name] {
			continue
		}
		body, err := current(files, parts, name)
		if err != nil {
			return err
		}
		sec, err := parseTree(body)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		sec.walk(func(n *node) bool {
			if n.name == "fieldBegin" {
				ids[n.get("id")] = true
				ids[n.get("fieldid")] = true
			}
			return true
		})
	}
	left := 0
	root.walk(func(n *node) bool {
		if n.name != "memo" {
			return true
		}
		if ids[n.get("id")] && ids[n.get("parentId")] {
			left++
		} else {
			n.remove()
		}
		return false
	})
	if left == 0 {
		removed[memoLinks] = true
	} else if root.touched {
		parts[memoLinks] = render(raw, root)
	}
	return nil
}

// cleanMetadata empties the title in content.hpf when its text is no
// longer in the document: Hancom Office fills an empty title with the
// first line of the text. With strict, a title that never was in the text
// goes too, and so do the subject, description and keywords, unless their
// text is in what is kept; the author names and dates stay.
func cleanMetadata(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool, strict bool) error {
	hpf, err := current(files, parts, hpfName)
	if err != nil {
		return err
	}
	root, err := parseTree(hpf)
	if err != nil {
		return err
	}
	var fields []*node
	root.walk(func(n *node) bool {
		switch {
		case n.name == "title":
			fields = append(fields, n)
		case strict && n.name == "meta":
			switch n.get("name") {
			case "subject", "description", "keyword":
				fields = append(fields, n)
			}
		}
		return true
	})
	var before, after string
	read := false
	for _, n := range fields {
		text, err := squeeze(hpf[n.start:n.end])
		if err != nil {
			return err
		}
		if text == "" {
			continue
		}
		if !read {
			if before, after, err = bodyTexts(files, parts, removed); err != nil {
				return err
			}
			read = true
		}
		if strings.Contains(after, text) || !strict && !strings.Contains(before, text) {
			continue
		}
		n.clear()
	}
	if root.touched {
		parts[hpfName] = render(hpf, root)
	}
	return nil
}

// bodyTexts returns the squeezed text of the sections of the original and
// of the document to write.
func bodyTexts(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool) (before, after string, err error) {
	var b, a strings.Builder
	for name := range files {
		if !isSection(name) {
			continue
		}
		raw, err := readFile(files, name)
		if err != nil {
			return "", "", err
		}
		s, err := squeeze(raw)
		if err != nil {
			return "", "", fmt.Errorf("%s: %w", name, err)
		}
		b.WriteString(s + "\n")
		if removed[name] {
			continue
		}
		if out, ok := parts[name]; ok {
			if s, err = squeeze(out); err != nil {
				return "", "", fmt.Errorf("%s: %w", name, err)
			}
		}
		a.WriteString(s + "\n")
	}
	return b.String(), a.String(), nil
}

// squeeze returns the text of an XML part or element without white space.
func squeeze(raw []byte) (string, error) {
	dec := xmldepth.NewDecoder(bytes.NewReader(raw))
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return b.String(), nil
		}
		if err != nil {
			return "", err
		}
		if t, ok := tok.(xml.CharData); ok {
			for _, r := range string(t) {
				if !unicode.IsSpace(r) {
					b.WriteRune(r)
				}
			}
		}
	}
}

// fixLists takes the removed parts out of the lists of the package,
// content.hpf and the parts in META-INF, and gives the renamed ones their
// new names there.
func fixLists(files map[string]*zip.File, parts map[string][]byte, removed map[string]bool, rename map[string]string) error {
	hpf, err := current(files, parts, hpfName)
	if err != nil {
		return err
	}
	if parts[hpfName], err = editManifest(hpf, removed, rename); err != nil {
		return fmt.Errorf("%s: %w", hpfName, err)
	}
	for _, name := range []string{containerXML, containerRDF, odfManifest} {
		if files[name] == nil || removed[name] {
			continue
		}
		raw, err := current(files, parts, name)
		if err != nil {
			return err
		}
		root, err := parseTree(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		root.walk(func(n *node) bool {
			for _, a := range n.attr {
				switch a.Name.Local {
				case "full-path", "resource", "about":
				default:
					continue
				}
				switch {
				case removed[a.Value]:
					x := n
					// An rdf:Description that says nothing else goes whole.
					if a.Name.Local == "resource" && n.parent != nil && n.parent.name == "Description" && len(n.parent.kids) == 1 {
						x = n.parent
					}
					if x.parent != nil {
						x.remove()
					}
					return false
				case rename[a.Value] != "":
					n.setAttr(rawName(raw[n.start:n.tagEnd], a.Name.Local), rename[a.Value])
				}
			}
			return true
		})
		if root.touched {
			parts[name] = render(raw, root)
		}
	}
	return nil
}

// rawName returns the name of the attribute local as tag spells it, with
// its namespace prefix.
func rawName(tag []byte, local string) string {
	m := regexp.MustCompile(`\s((?:[^\s=:"'<>]+:)?` + regexp.QuoteMeta(local) + `)\s*=`).FindSubmatch(tag)
	if m == nil {
		return local
	}
	return string(m[1])
}
