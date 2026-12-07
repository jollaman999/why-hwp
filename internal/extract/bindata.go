package extract

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"strings"
)

const (
	binPrefix   = "BinData/"
	odfManifest = "META-INF/manifest.xml"
)

// binItem is a content.hpf manifest item of a file in BinData/: a picture,
// an OLE object, an embedded font or other binary data.
type binItem struct {
	n         *node
	id, href  string
	keys      []string // the strings a reference to the item can use
	origRef   bool
	outRef    bool
	inPackage bool
}

// pruneBinData removes the content.hpf BinData items that the original
// document refers to and the cut one no longer does, and the files that no
// remaining item points at with their META-INF/manifest.xml entries. An
// item counts as referred to when its manifest id, its path or its file
// name is the value of an attribute or the whole text of an element in any
// XML part other than the manifest entries of BinData files, or occurs
// anywhere in a part that is not XML or does not read as XML. An item the
// original does not refer to that way is kept, as it may be used in a way
// this does not see. It returns the number of files removed from the
// package and their compressed size.
func pruneBinData(zr *zip.Reader, files map[string]*zip.File, parts map[string][]byte, removed map[string]bool) (int, int64, error) {
	hpf, ok := parts[hpfName]
	if !ok {
		var err error
		if hpf, err = readFile(files, hpfName); err != nil {
			return 0, 0, err
		}
	}
	root, err := parseTree(hpf)
	if err != nil {
		return 0, 0, err
	}
	var items []*binItem
	keys := map[string]bool{}
	root.walk(func(n *node) bool {
		if n.name != "item" || !strings.HasPrefix(n.get("href"), binPrefix) {
			return true
		}
		it := &binItem{n: n, id: n.get("id"), href: n.get("href")}
		it.keys = []string{it.href, path.Base(it.href), "../" + it.href}
		if it.id != "" {
			it.keys = append(it.keys, it.id)
		}
		for _, k := range it.keys {
			keys[k] = true
		}
		_, it.inPackage = files[it.href]
		items = append(items, it)
		return false
	})
	if len(items) == 0 {
		return 0, 0, nil
	}

	origFound := map[string]bool{}
	outFound := map[string]bool{}
	for _, f := range zr.File {
		if f.Name == "mimetype" || strings.HasPrefix(f.Name, binPrefix) {
			continue
		}
		orig, err := readFile(files, f.Name)
		if err != nil {
			return 0, 0, err
		}
		found := refsIn(f.Name, orig, keys)
		for k := range found {
			origFound[k] = true
		}
		if removed[f.Name] {
			continue
		}
		if b, edited := parts[f.Name]; edited {
			found = refsIn(f.Name, b, keys)
		}
		for k := range found {
			outFound[k] = true
		}
	}

	cut := false
	held := map[string]bool{} // files an item that stays points at
	for _, it := range items {
		for _, k := range it.keys {
			it.origRef = it.origRef || origFound[k]
			it.outRef = it.outRef || outFound[k]
		}
		if !it.origRef || it.outRef {
			held[it.href] = true
			continue
		}
		it.n.remove()
		cut = true
	}
	if !cut {
		return 0, 0, nil
	}
	parts[hpfName] = render(hpf, root)

	gone := map[string]bool{}
	count := 0
	var size int64
	for _, it := range items {
		if it.n.kept() || held[it.href] || gone[it.href] {
			continue
		}
		gone[it.href] = true
		if it.inPackage {
			removed[it.href] = true
			size += int64(files[it.href].CompressedSize64)
			count++
		}
	}

	if files[odfManifest] != nil && !removed[odfManifest] {
		man, ok := parts[odfManifest]
		if !ok {
			if man, err = readFile(files, odfManifest); err != nil {
				return 0, 0, err
			}
		}
		mroot, err := parseTree(man)
		if err != nil {
			return 0, 0, err
		}
		changed := false
		mroot.walk(func(n *node) bool {
			if n.name == "file-entry" && gone[n.get("full-path")] {
				n.remove()
				changed = true
			}
			return true
		})
		if changed {
			parts[odfManifest] = render(man, mroot)
		}
	}
	return count, size, nil
}

// refsIn returns which of keys part name refers to. In content.hpf the
// BinData items themselves, and in META-INF/manifest.xml the entries of
// BinData files, are lists of the files rather than references to them.
func refsIn(name string, data []byte, keys map[string]bool) map[string]bool {
	found := map[string]bool{}
	if !isXMLPart(name) {
		anyIn(data, keys, found)
		return found
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			anyIn(data, keys, found)
			return found
		}
		switch t := tok.(type) {
		case xml.StartElement:
			text.Reset()
			if name == hpfName && t.Name.Local == "item" && strings.HasPrefix(attrOf(t, "href"), binPrefix) ||
				name == odfManifest && t.Name.Local == "file-entry" && strings.HasPrefix(attrOf(t, "full-path"), binPrefix) {
				continue
			}
			for _, a := range t.Attr {
				if keys[a.Value] {
					found[a.Value] = true
				}
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if s := strings.TrimSpace(text.String()); keys[s] {
				found[s] = true
			}
			text.Reset()
		}
	}
	return found
}

// isXMLPart reports whether a package part is read as XML.
func isXMLPart(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".xml", ".hpf", ".rdf":
		return true
	}
	return false
}

// anyIn adds to found the keys that occur anywhere in data.
func anyIn(data []byte, keys map[string]bool, found map[string]bool) {
	for k := range keys {
		if bytes.Contains(data, []byte(k)) {
			found[k] = true
		}
	}
}

func attrOf(se xml.StartElement, name string) string {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
