//go:build medium

package settings

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

const brokenSettings = "{\n  \"entries\": [\n    {\"name\": \"Docs\" \"kind\": \"url\", \"url\": \"https://docs.example\"}\n  ]\n}\n"

func (r *browserRig) eval(js string, res any) {
	r.t.Helper()
	if err := chromedp.Run(r.ctx, chromedp.Evaluate(js, res)); err != nil {
		r.t.Fatalf("%s: %v", js, err)
	}
}

func (r *browserRig) poll(js, why string) {
	r.t.Helper()
	if err := chromedp.Run(r.ctx, chromedp.Poll(js, nil, chromedp.WithPollingTimeout(15*time.Second))); err != nil {
		r.t.Fatalf("%s: %v", why, err)
	}
}

func TestBrowserTheJSONEditorHighlightsChecksAndNeverTrapsTheKeyboard(t *testing.T) {
	r := startBrowser(t)
	if err := os.WriteFile(r.store.Path, []byte(brokenSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	r.axeTheBrokenJSONPage(t)
	// A problem: the gutter marks line 3, Save is off, and the problem names the line.
	r.poll(`document.querySelector(".gutter .bad") !== null && document.querySelector("#json-status button.primary").disabled`, "the problem is marked and Save is off")
	var bad string
	r.eval(`document.querySelector(".gutter .bad").textContent + "|" + document.querySelector("#json-errors a").textContent`, &bad)
	if bad != "3|line 3, column 21: missing comma" {
		t.Errorf("the marked line and the problem: %q", bad)
	}
	r.checkTabKeys(t)
	r.fixFormatAndSave(t)
}

// axeTheBrokenJSONPage opens the editor on a file with a problem in both themes and runs axe on it.
func (r *browserRig) axeTheBrokenJSONPage(t *testing.T) {
	t.Helper()
	axe, err := os.ReadFile(filepath.Join("testdata", "axe.min.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, scheme := range []string{"light", "dark"} {
		r.theme(scheme)
		r.open("/json")
		r.poll(`document.querySelector(".jsoned.on") !== null && document.querySelector(".hl .tk-key") !== null`, "the highlight is drawn")
		for _, v := range r.axeViolations(string(axe)) {
			t.Errorf("%s theme, the JSON page with a problem: %s", scheme, v)
		}
	}
}

// checkTabKeys: Tab inserts two spaces, and Escape then Tab leaves the editor.
func (r *browserRig) checkTabKeys(t *testing.T) {
	t.Helper()
	if err := chromedp.Run(r.ctx, chromedp.Focus("#json-text", chromedp.ByQuery)); err != nil {
		t.Fatal(err)
	}
	r.eval(`(function(){var t=document.getElementById("json-text");t.setSelectionRange(0,0);return 0})()`, nil)
	r.key("\t")
	var head string
	r.eval(`document.getElementById("json-text").value.slice(0, 4)`, &head)
	if head != "  {\n" {
		t.Errorf("Tab inserted two spaces: %q", head)
	}
	r.key("\x1b")
	r.key("\t")
	var active string
	r.eval(`document.activeElement.id + "|" + document.activeElement.tagName`, &active)
	if strings.HasPrefix(active, "json-text") {
		t.Fatalf("Escape then Tab must leave the editor, focus is on %s", active)
	}
}

const settled = ` && document.querySelector(".htmx-settling, .htmx-swapping") === null`

// fixFormatAndSave: valid text turns Save on by itself, Format indents it, Save writes the file.
func (r *browserRig) fixFormatAndSave(t *testing.T) {
	t.Helper()
	r.eval(`(function(){var t=document.getElementById("json-text");t.value='{"entries":[{"name":"Docs","kind":"url","url":"https://docs.example"}]}';t.dispatchEvent(new Event("input",{bubbles:true}));return 0})()`, nil)
	r.poll(`document.querySelector("#json-status button.primary") && !document.querySelector("#json-status button.primary").disabled && document.querySelector(".gutter .bad") === null`+settled, "Save turns on when the text is valid")
	r.eval(`document.querySelector("#json-status button[data-format]").click()`, nil)
	r.poll(`document.getElementById("json-text").value.indexOf('\n    {') >= 0`+settled, "Format indents with two spaces")
	r.eval(`document.querySelector("#json-status button.primary").click()`, nil)
	r.expectText("#content", "Saved")
	if data, err := os.ReadFile(r.store.Path); err != nil || !strings.Contains(string(data), "docs.example") || strings.Contains(string(data), "missing") {
		t.Fatalf("the file holds the fixed text: %v\n%s", err, data)
	}
}

func TestBrowserThePreviewsFillInBecauseTheirSwapsSelectNothingFromThePage(t *testing.T) {
	r := startBrowser(t)
	r.open("/pages?new=1")
	r.poll(`document.getElementById("page-preview") && document.getElementById("page-preview").textContent.indexOf("No groups yet") >= 0`, "the page preview says what the page shows")
	r.open("/appearance")
	r.eval(`(function(){var a=document.getElementById("art");a.value="hi";a.dispatchEvent(new Event("input",{bubbles:true}));return 0})()`, nil)
	r.poll(`document.getElementById("preview") && document.getElementById("preview").textContent.indexOf("hi") >= 0`, "the banner preview shows the pasted art")
}

// infoBoxes are the rendered boxes of every (i) icon on the page, each with the line height of the text it sits in.
const infoBoxes = `JSON.stringify(Array.from(document.querySelectorAll("button.info")).map(function (b) {
  b.scrollIntoView({block: "center"});
  var s = b.querySelector("svg").getBoundingClientRect(), r = b.getBoundingClientRect();
  var host = b.closest("legend, h1, h2, h3, label, p, div") || b.parentElement;
  var lh = parseFloat(getComputedStyle(host).lineHeight);
  if (isNaN(lh)) { lh = 1.2 * parseFloat(getComputedStyle(host).fontSize); }
  return {label: b.getAttribute("aria-label"), w: s.width, h: s.height, bw: r.width, bh: r.height, lh: lh, hit: ["left", "right", "top", "bottom"].every(function (side) {
    var x = r.left + r.width / 2, y = r.top + r.height / 2;
    if (side === "left") { x = r.left - 3.5; } else if (side === "right") { x = r.right + 3.5; } else if (side === "top") { y = r.top - 3.5; } else { y = r.bottom + 3.5; }
    var el = document.elementFromPoint(x, y);
    return el === b || b.contains(el);
  }), border: getComputedStyle(b).borderTopWidth, bg: getComputedStyle(b).backgroundColor};
}))`

type infoBox struct {
	Label  string
	W, H   float64
	BW, BH float64
	LH     float64
	Hit    bool
	Border string
	Bg     string
}

// infoProblems says what is wrong with one (i) icon: not round, taller than its line, no 24px hit area, a border or
// background, or a label that does not start with "About ".
func infoProblems(b infoBox) []string {
	var out []string
	if math.Abs(b.W-b.H) > 1 || b.W < 8 {
		out = append(out, fmt.Sprintf("the icon is %.1f by %.1f, want a circle", b.W, b.H))
	}
	if b.H > b.LH+0.5 {
		out = append(out, fmt.Sprintf("the icon is %.1f tall, taller than its %.1f line", b.H, b.LH))
	}
	if !b.Hit {
		out = append(out, fmt.Sprintf("the hit area does not reach 24px (the button is %.1f by %.1f)", b.BW, b.BH))
	}
	if b.Border != "0px" || b.Bg != "rgba(0, 0, 0, 0)" {
		out = append(out, fmt.Sprintf("border %s, background %s", b.Border, b.Bg))
	}
	if !strings.HasPrefix(b.Label, "About ") {
		out = append(out, "the label does not start with About")
	}
	return out
}

func TestBrowserEveryInfoIconIsASmallRoundGlyphNotTallerThanItsLine(t *testing.T) {
	r := startBrowser(t)
	seen := 0
	for _, scheme := range []string{"light", "dark"} {
		r.theme(scheme)
		for _, view := range axeViews() {
			r.open(view)
			var out string
			r.eval(infoBoxes, &out)
			var boxes []infoBox
			if err := json.Unmarshal([]byte(out), &boxes); err != nil {
				t.Fatal(err)
			}
			seen += len(boxes)
			for _, b := range boxes {
				for _, p := range infoProblems(b) {
					t.Errorf("%s %s %q: %s", scheme, view, b.Label, p)
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no (i) icon found on any page")
	}
}

func TestBrowserTheJSONHighlightColorsEachKindOfTokenAndLeavesTheRestPlain(t *testing.T) {
	r := startBrowser(t)
	if err := os.WriteFile(r.store.Path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r.open("/json")
	r.poll(`document.querySelector(".jsoned.on") !== null`, "the editor is painted")
	r.typeInto("#json-text", `{"a": [1, -2.5e3, true, nul, -, "x"], "b": "q"}`)
	var got string
	r.eval(`Array.from(document.querySelectorAll(".hl code span")).map(function(s){return s.className.replace("tk-","")+"="+s.textContent}).join("|")`, &got)
	want := `punct={|key="a"|punct=:|punct=[|num=1|punct=,|num=-2.5e3|punct=,|lit=true|punct=,|punct=,|punct=,|str="x"|punct=]|punct=,|key="b"|punct=:|str="q"|punct=}`
	if got != want {
		t.Errorf("the colored tokens:\n got %s\nwant %s", got, want)
	}
	// The text itself is never altered by the painting: the highlight and the textarea hold the same characters.
	var same bool
	r.eval(`document.querySelector(".hl code").textContent.replace(/\n$/, "") === document.getElementById("json-text").value`, &same)
	if !same {
		t.Error("the highlighted copy holds the text as typed")
	}
	// An unterminated string is still one token.
	r.typeInto("#json-text", `{"open`)
	r.eval(`document.querySelector(".hl code span.tk-str, .hl code span.tk-key").textContent`, &got)
	if got != `"open` {
		t.Errorf("an unterminated string is one token: %q", got)
	}
}
