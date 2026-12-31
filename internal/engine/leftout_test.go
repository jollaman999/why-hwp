package engine

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// convertWarned converts name to PDF and returns the warnings.
func convertWarned(t *testing.T, name string) []string {
	t.Helper()
	warns := offline(t)
	if err := Convert(testCtx(t), name, filepath.Join(t.TempDir(), "out.pdf"), "pdf"); err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(*warns, func(s string) bool { return strings.Contains(s, "font") })
}

// One broken picture used to fail the PDF of the whole document.
func TestPDFBrokenPicture(t *testing.T) {
	needEngine(t)
	name := editSampleParts(t, map[string]func(string) string{"BinData/image1.png": func(s string) string {
		at := strings.Index(s, "IDAT") + len("IDAT")
		return s[:at] + "\xff\xff\xff" + s[at+3:]
	}})
	warns := convertWarned(t, name)
	if len(warns) != 1 || !strings.Contains(warns[0], "picture") {
		t.Errorf("warnings %q, want one about a picture", warns)
	}
	if warns := convertWarned(t, filepath.Join("..", "..", "testdata", "sample.hwpx")); len(warns) != 0 {
		t.Errorf("unchanged sample: warnings %q", warns)
	}
}

// So did a link in vertical text.
func TestPDFVerticalLink(t *testing.T) {
	needEngine(t)
	link := `<hp:ctrl><hp:fieldBegin id="77001" type="HYPERLINK" name="" editable="0" dirty="0" zorder="-1" fieldid="627272811">` +
		`<hp:parameters cnt="1" name=""><hp:stringParam name="Command">https\://example.com;1;0;0;</hp:stringParam></hp:parameters></hp:fieldBegin></hp:ctrl>` +
		`<hp:t>가나다</hp:t><hp:ctrl><hp:fieldEnd beginIDRef="77001" fieldid="627272811"/></hp:ctrl>`
	for _, dir := range []string{"HORIZONTAL", "VERTICAL"} {
		var d boxDoc
		d.table(1, 0, 1282, noLines)
		body := strings.Replace(strings.Replace(d.b.String(), boxText, link, 1), `textDirection="HORIZONTAL"`, `textDirection="`+dir+`"`, 1)
		name := editSample(t, func(s string) string {
			return s[:strings.Index(s, "<hp:linesegarray>")] + "</hp:p>" + body + "</hs:sec>"
		})
		warns := convertWarned(t, name)
		if want := dir == "VERTICAL"; (len(warns) == 1 && strings.Contains(warns[0], "link")) != want {
			t.Errorf("%s: warnings %q", dir, warns)
		}
	}
}
