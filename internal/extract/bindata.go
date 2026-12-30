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

// dataItem is a part that holds binary or chart data, with the content.hpf
// item that lists it: a picture, an OLE object, an embedded font or other
// file in BinData/, a linked file outside the package, or a chart, which
// content.hpf does not list.
type dataItem struct {
	n       *node // nil when content.hpf does not list the part
	href    string
	keys    []string // the strings a reference to the item can use
	origRef bool
	outRef  bool
}

func newDataItem(n *node, id, href string) *dataItem {
	it := &dataItem{n: n, href: href, keys: []string{href, path.Base(href), "../" + href}}
	if id != "" {
		it.keys = append(it.keys, id)
	}
	return it
}

// pruneData removes the BinData and Chart parts, and their content.hpf
// items, that the original document refers to and the one to write no
// longer does. With strict it removes all that the one to write does not
// refer to, and the BinData files that content.hpf does not list. An item
// counts as referred to when its manifest id, its path or its file name is
// the value of an attribute or the whole text of an element in any XML part
// other than the lists of files, or occurs anywhere in a part that is not
// XML or does not read as XML. It returns the number of files removed from
// the package and their compressed size.
func pruneData(zr *zip.Reader, files map[string]*zip.File, parts map[string][]byte, removed map[string]bool, strict bool) (int, int64, error) {
	hpf, err := current(files, parts, hpfName)
	if err != nil {
		return 0, 0, err
	}
	root, err := parseTree(hpf)
	if err != nil {
		return 0, 0, err
	}
	var items []*dataItem
	listed := map[string]bool{}
	root.walk(func(n *node) bool {
		if n.name != "item" {
			return true
		}
		href := n.get("href")
		if isData(href) || n.get("isEmbeded") == "0" && files[href] == nil {
			items = append(items, newDataItem(n, n.get("id"), href))
			listed[href] = true
		}
		return false
	})
	held := map[string]bool{} // files that stay
	for _, f := range zr.File {
		switch {
		case !isData(f.Name) || strings.HasSuffix(f.Name, "/") || listed[f.Name]:
		case strings.HasPrefix(f.Name, chartDir):
			items = append(items, newDataItem(nil, "", f.Name))
		case !strict:
			held[f.Name] = true
		}
	}
	keys := map[string]bool{}
	for _, it := range items {
		for _, k := range it.keys {
			keys[k] = true
		}
	}

	origFound := map[string]bool{}
	outFound := map[string]bool{}
	for _, f := range zr.File {
		if len(items) == 0 {
			break
		}
		if f.Name == "mimetype" || isData(f.Name) {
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
	for _, it := range items {
		for _, k := range it.keys {
			it.origRef = it.origRef || origFound[k]
			it.outRef = it.outRef || outFound[k]
		}
		if it.outRef || !strict && !it.origRef {
			held[it.href] = true
		} else if it.n != nil {
			it.n.remove()
		}
	}
	if root.touched {
		parts[hpfName] = render(hpf, root)
	}
	count := 0
	var size int64
	for name, f := range files {
		if isData(name) && !held[name] {
			removed[name] = true
			if !strings.HasSuffix(name, "/") {
				size += int64(f.CompressedSize64)
				count++
			}
		}
	}
	return count, size, nil
}

func isData(name string) bool {
	return strings.HasPrefix(name, binPrefix) || strings.HasPrefix(name, chartDir)
}

// refsIn returns which of keys part name refers to. The items of
// content.hpf and the entries of META-INF/manifest.xml are lists of the
// files rather than references to them.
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
			if name == hpfName && t.Name.Local == "item" || name == odfManifest && t.Name.Local == "file-entry" {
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
