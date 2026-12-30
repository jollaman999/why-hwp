package extract

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"

	"github.com/jollaman999/why-hwp/internal/xmldepth"
)

// node is one element of a part with its byte range in the original bytes.
// Changes are marked on the tree and written in one pass: an element with
// no change in it is copied byte for byte, so namespace prefixes,
// attribute order and everything that is not cut stay as they were.
type node struct {
	name                           string // local name
	attr                           []xml.Attr
	start, tagEnd, closeStart, end int
	self                           bool // written as <x .../>
	parent                         *node
	kids                           []*node

	drop    bool              // left out of the output
	touched bool              // the node or something in it changed
	empty   bool              // written without its content
	set     map[string]string // attribute values to write in the start tag
	unset   []string          // attributes to leave out of the start tag
	cut     map[int]bool      // text left out, by the index of the child it comes before
	order   []*node           // children in a new order, written without the text between them
}

func parseTree(raw []byte) (*node, error) {
	dec := xmldepth.NewDecoder(bytes.NewReader(raw))
	var root *node
	var stack []*node
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, attr: t.Attr, start: before, tagEnd: int(dec.InputOffset())}
			n.self = n.tagEnd >= 2 && raw[n.tagEnd-2] == '/' && raw[n.tagEnd-1] == '>'
			if len(stack) > 0 {
				n.parent = stack[len(stack)-1]
				n.parent.kids = append(n.parent.kids, n)
			} else if root == nil {
				root = n
			}
			stack = append(stack, n)
		case xml.EndElement:
			n := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			n.end = int(dec.InputOffset())
			n.closeStart = before
			if n.self {
				n.closeStart = n.end
			}
		}
	}
	if root == nil {
		return nil, fmt.Errorf("no root element")
	}
	return root, nil
}

func (n *node) get(name string) string {
	for _, a := range n.attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *node) getInt(name string) (int, bool) {
	v, err := strconv.Atoi(n.get(name))
	return v, err == nil
}

// child returns the first child named name, or nil.
func (n *node) child(name string) *node {
	for _, k := range n.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (n *node) children(name string) []*node {
	var out []*node
	for _, k := range n.kids {
		if k.name == name {
			out = append(out, k)
		}
	}
	return out
}

func (n *node) touch() {
	for x := n; x != nil && !x.touched; x = x.parent {
		x.touched = true
	}
}

func (n *node) remove() {
	n.drop = true
	if n.parent != nil {
		n.parent.touch()
	}
}

// clear empties the element: its tags stay.
func (n *node) clear() {
	n.empty = true
	n.touch()
}

func (n *node) setAttr(name, value string) {
	if _, ok := n.set[name]; !ok && n.get(name) == value {
		return
	}
	if n.set == nil {
		n.set = map[string]string{}
	}
	n.set[name] = value
	n.touch()
}

// dropAttr leaves an attribute out of the start tag.
func (n *node) dropAttr(name string) {
	n.unset = append(n.unset, name)
	n.touch()
}

// textGaps returns the byte range of the text before each child and, last,
// of the text after the last one.
func (n *node) textGaps() [][2]int {
	if n.self {
		return nil
	}
	gaps := make([][2]int, 0, len(n.kids)+1)
	pos := n.tagEnd
	for _, k := range n.kids {
		gaps = append(gaps, [2]int{pos, k.start})
		pos = k.end
	}
	return append(gaps, [2]int{pos, n.closeStart})
}

// cutGap leaves out the text before child i, or after the last child when
// i is their number.
func (n *node) cutGap(i int) {
	if n.cut == nil {
		n.cut = map[int]bool{}
	}
	n.cut[i] = true
	n.touch()
}

// kept reports whether n is in the output.
func (n *node) kept() bool {
	for x := n; x != nil; x = x.parent {
		if x.drop {
			return false
		}
	}
	return true
}

// walk calls f for n and every element in it, in document order. f
// returns false to skip the element's children.
func (n *node) walk(f func(*node) bool) {
	if !f(n) {
		return
	}
	for _, k := range n.kids {
		k.walk(f)
	}
}

func render(raw []byte, root *node) []byte {
	var b bytes.Buffer
	b.Write(raw[:root.start])
	write(&b, raw, root)
	b.Write(raw[root.end:])
	return b.Bytes()
}

func write(b *bytes.Buffer, raw []byte, n *node) {
	if n.drop {
		return
	}
	if !n.touched {
		b.Write(raw[n.start:n.end])
		return
	}
	tag := string(raw[n.start:n.tagEnd])
	for _, name := range n.unset {
		tag = regexp.MustCompile(`\s`+regexp.QuoteMeta(name)+`\s*=\s*("[^"]*"|'[^']*')`).ReplaceAllString(tag, "")
	}
	b.WriteString(startTag(tag, n.set))
	if n.self {
		return
	}
	if n.empty {
		b.Write(raw[n.closeStart:n.end])
		return
	}
	if n.order != nil {
		for _, k := range n.order {
			write(b, raw, k)
		}
		b.Write(raw[n.closeStart:n.end])
		return
	}
	pos := n.tagEnd
	for i, k := range n.kids {
		if !n.cut[i] {
			b.Write(raw[pos:k.start])
		}
		write(b, raw, k)
		pos = k.end
	}
	if n.cut[len(n.kids)] {
		pos = n.closeStart
	}
	b.Write(raw[pos:n.end])
}

// startTag sets attribute values in a start tag; an attribute it does not
// have is added at the end.
func startTag(tag string, set map[string]string) string {
	names := make([]string, 0, len(set))
	for k := range set {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, name := range names {
		v := escAttr(set[name])
		re := regexp.MustCompile(`(\s` + regexp.QuoteMeta(name) + `\s*=\s*)("[^"]*"|'[^']*')`)
		if loc := re.FindStringSubmatchIndex(tag); loc != nil {
			tag = tag[:loc[4]] + `"` + v + `"` + tag[loc[5]:]
			continue
		}
		end := len(tag) - 1
		if tag[end-1] == '/' {
			end--
		}
		tag = tag[:end] + ` ` + name + `="` + v + `"` + tag[end:]
	}
	return tag
}

func escAttr(s string) string {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return s
	}
	return b.String()
}
