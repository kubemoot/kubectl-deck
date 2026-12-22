//go:build medium

package settings

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const dashSeed = `{"entries":[{"name":"Dash","kind":"url","url":"https://a.example"}]}`

func (r *browserRig) seedFile(text string) {
	r.t.Helper()
	if err := os.WriteFile(r.store.Path, []byte(text), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// type sets a field's value the way typing does: the value, then an input event.
func (r *browserRig) typeInto(sel, value string) {
	r.t.Helper()
	r.eval(fmt.Sprintf(`(function(){var e=document.querySelector(%q);e.value=%q;e.dispatchEvent(new Event("input",{bubbles:true}));return 0})()`, sel, value), nil)
}

func (r *browserRig) click(sel string) {
	r.t.Helper()
	r.eval(fmt.Sprintf(`document.querySelector(%q).click()`, sel), nil)
}

// barShape describes the bars of the page: how many forms and bars there are, whether each bar ends its form, and
// where the bar sits.
const barShape = `(function(){var forms=document.querySelectorAll("form.edit:not(.auto)"),n=0,last=true,at="";
forms.forEach(function(f){var b=f.querySelector(".bar");
if(!b&&f.id){var s=document.querySelector('.bar button[form="'+f.id+'"]');b=s?s.closest(".bar"):null;
if(b&&b.parentElement.lastElementChild!==b){last=false}}
if(!b){last=false;return}n+=1;
if(f.contains(b)){for(var x=b;x!==f;x=x.parentElement){if(x.parentElement.lastElementChild!==x){last=false}}}
at=Math.round(b.getBoundingClientRect().left)});
return forms.length+" forms, "+n+" bars, last="+last+", at "+at})()`

func TestBrowserEverySectionHasOneBarInTheSamePlaceOnDirectLoadAndAfterASwap(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	for _, path := range []string{"/appearance", "/entries?item=Dash", "/pages?new=1", "/json", "/groups?new=1"} {
		r.open(path)
		var direct string
		r.eval(barShape, &direct)
		r.open("/discovery")
		name := strings.SplitN(strings.TrimPrefix(path, "/"), "?", 2)[0]
		r.click(fmt.Sprintf(`#nav a[href$="/%s"]`, name))
		r.poll(fmt.Sprintf(`document.querySelector("#nav a.current").getAttribute("href").endsWith("/%s") && document.getElementById("page-title") !== null`+settled, name), "the section swapped in")
		if name == "pages" || name == "groups" {
			r.click(`.items a.new`)
		}
		r.poll(`document.querySelector("form.edit:not(.auto)") !== null`, path+": the form swapped in")
		var swapped string
		r.eval(barShape, &swapped)
		if direct != swapped || !strings.Contains(direct, "last=true") || strings.HasPrefix(direct, "0 forms") {
			t.Errorf("%s: direct %q, after a swap %q", path, direct, swapped)
		}
	}
}

func TestBrowserATogglePromptsNothingAndApplies(t *testing.T) {
	r := startBrowser(t)
	r.open("/appearance")
	r.click("#mouse")
	r.poll(`document.getElementById("message") && document.getElementById("message").textContent.toLowerCase().indexOf("saved") >= 0`, "the toggle saved at once")
	r.poll(`document.getElementById("live").textContent.toLowerCase().indexOf("saved") >= 0`, "the live region says Saved")
	if data, _ := os.ReadFile(r.store.Path); !strings.Contains(string(data), `"mouse": false`) {
		t.Fatalf("the toggle was written:\n%s", data)
	}
	var open bool
	r.eval(`!!document.querySelector("dialog#leave[open]")`, &open)
	if open {
		t.Error("a toggle asks nothing")
	}
	r.open("/discovery")
	r.click("#catalog")
	r.poll(`document.getElementById("message") && document.getElementById("message").textContent.toLowerCase().indexOf("saved") >= 0`, "the catalog toggle saved at once")
	r.poll(`document.activeElement && document.activeElement.id === "catalog"`, "the focus stays on the toggle")
}

func TestBrowserLeavingAnEditedFormForARowActionPromptsAndStayAndDiscardWork(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	r.open("/entries?item=Dash")
	r.typeInto("#f-description", "typed")
	r.click("button.star")
	r.waitDialogOpen()
	r.click(`dialog#leave button[value="stay"]`)
	r.waitDialogClosed()
	r.expectValue("#f-description", "typed")
	if data, _ := os.ReadFile(r.store.Path); strings.Contains(string(data), "favorite") {
		t.Fatalf("Stay did not run the action:\n%s", data)
	}
	r.click("button.star")
	r.waitDialogOpen()
	r.click(`dialog#leave button[value="discard"]`)
	r.poll(`document.querySelector("button.star").getAttribute("aria-pressed") === "true"`, "Discard ran the action")
	r.expectValue("#f-description", "")
}

func TestBrowserSaveInThePromptSavesThenLeaves(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	r.open("/entries?item=Dash")
	r.typeInto("#f-description", "typed")
	r.click("#nav a[href$='/pages']")
	r.waitDialogOpen()
	r.click(`dialog#leave button[value="save"]`)
	r.poll(`document.querySelector("#nav a.current").getAttribute("href").endsWith("/pages")`, "the page was left after the save")
	if data, _ := os.ReadFile(r.store.Path); !strings.Contains(string(data), `"description": "typed"`) {
		t.Fatalf("the edit was saved:\n%s", data)
	}
}

func TestBrowserDiscardChangesRestoresTheSavedValuesInPlace(t *testing.T) {
	r := startBrowser(t)
	r.open("/appearance")
	r.typeInto("#art", "hello")
	r.poll(`document.getElementById("bannerMode").value === "pasted"`, "pasting art chooses the pasted art")
	r.poll(`document.getElementById("art-note") && document.getElementById("art-note").textContent.indexOf("pasted") >= 0`, "and says so")
	r.typeInto("#bannerColor", "red")
	r.click("[data-discard-form]")
	r.poll(`document.getElementById("art").value === "" && document.getElementById("bannerColor").value === "" && document.getElementById("bannerMode").value !== "pasted"`, "the saved values are back")
	r.poll(`document.getElementById("live").textContent === "Changes discarded"`, "it says so")
	var where string
	r.eval(`location.pathname`, &where)
	if !strings.HasSuffix(where, "/appearance") {
		t.Errorf("Discard changes stays on the page: %s", where)
	}
	var open bool
	r.eval(`!!document.querySelector("dialog#leave[open]")`, &open)
	r.click("#nav a[href$='/pages']")
	r.eval(`!!document.querySelector("dialog#leave[open]")`, &open)
	if open {
		t.Error("a discarded form is not dirty: leaving asks nothing")
	}
}

func TestBrowserAPristineAppearancePageShowsNoErrorUntilSubmit(t *testing.T) {
	r := startBrowser(t)
	r.open("/appearance")
	r.poll(`document.getElementById("preview") !== null`+settled, "the page settled")
	var errs int
	r.eval(`document.querySelectorAll("#content .err, #content .err-summary").length`, &errs)
	if errs != 0 {
		t.Errorf("%d errors on an untouched page", errs)
	}
}

func TestBrowserJSONFormatSaveAndDiscardKeepTheHighlightingAndTheScroll(t *testing.T) {
	r := startBrowser(t)
	var b strings.Builder
	b.WriteString("{\n  \"entries\": [\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "    {\"name\": \"E%d\", \"kind\": \"url\", \"url\": \"https://e%d.example\"}", i, i)
		if i < 59 {
			b.WriteString(",")
		}
		b.WriteString("\n")
	}
	b.WriteString("  ]\n}\n")
	r.seedFile(b.String())
	r.open("/json")
	const painted = `document.querySelector(".jsoned.on") !== null && document.querySelector(".gutter").textContent.length > 20 && document.querySelector(".hl code").children.length > 10`
	r.poll(painted, "painted on load")
	r.eval(`(function(){var t=document.getElementById("json-text");t.scrollTop=300;t.setSelectionRange(5,5);t.dispatchEvent(new Event("scroll"));return 0})()`, nil)
	r.click("#json-status button[data-format]")
	r.poll(painted+settled, "painted after Format")
	r.poll(`document.getElementById("json-text").scrollTop > 100`, "the scroll position is kept")
	r.typeInto("#json-text", "{\"entries\": []}")
	r.poll(`document.querySelector(".gutter").textContent.length > 0`, "painted after an edit")
	r.click("[data-discard-form]")
	r.poll(`document.getElementById("json-text").value.indexOf('"E59"') >= 0`+settled, "Discard changes puts the saved text back")
	r.poll(painted+settled, "painted after Discard")
	r.poll(`document.getElementById("live").textContent.length > 0`, "something was announced")
	r.click("#json-status button.primary")
	r.poll(`document.getElementById("message") !== null && document.getElementById("message").textContent === "Saved"`+settled, "the save was answered")
	r.poll(painted, "painted after Save")
}

func TestBrowserACommandSaveWaitsForTheTerminalThenTheNoticeUpdatesLive(t *testing.T) {
	r := startBrowser(t)
	r.open("/entries?new=1")
	r.eval(`(function(){var k=document.getElementById("f-kind");k.value="command";k.dispatchEvent(new Event("change",{bubbles:true}));return 0})()`, nil)
	r.typeInto("#f-name", "Run")
	r.typeInto("#f-command", "echo")
	r.click("form.edit .bar button.primary")
	r.poll(`document.getElementById("message") && document.getElementById("message").textContent.indexOf("Waiting for your answer") >= 0`, "the save says it waits for the terminal")
	r.expectValue("#f-name", "Run")
	r.poll(`document.querySelector("li.waiting") !== null && document.getElementById("pending-title").textContent === "Waiting for the terminal"`, "the entry is listed as waiting")
	p := nextPending(r.t, &rig{s: r.srv})
	if err := p.Resolve(false); err != nil {
		t.Fatal(err)
	}
	r.poll(`document.getElementById("message").textContent === "Refused in the terminal; nothing was saved" && document.getElementById("pending-note") === null && document.querySelector("li.waiting") === null`, "the refusal replaces the message and the waiting notice goes, without a reload")
	r.poll(`document.getElementById("message").textContent.indexOf("Saved") < 0 && document.getElementById("live").textContent === "Refused in the terminal; nothing was saved"`, "a refusal never says Saved")
	r.expectValue("#f-name", "Run")
	r.click("form.edit .bar button.primary")
	r.poll(`document.getElementById("pending-note") !== null`, "the same change waits again")
	p = nextPending(r.t, &rig{s: r.srv})
	if err := p.Resolve(true); err != nil {
		t.Fatal(err)
	}
	r.poll(`document.getElementById("message") && document.getElementById("message").textContent === "Allowed in the terminal and saved" && document.getElementById("pending-note") === null && document.querySelector("li.waiting") === null`+settled, "the answer yes is told as the outcome")
	r.poll(`Array.prototype.some.call(document.querySelectorAll(".items li a span"), function(s){return s.textContent === "Run"})`, "the allowed entry is in the list")
}

func TestBrowserJSONDiscardSaysChangesDiscardedNotTheCheckResult(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	r.open("/json")
	r.typeInto("#json-text", "{\"entries\": []}")
	r.poll(`document.getElementById("json-status") !== null`+settled, "the edit was checked")
	r.click("[data-discard-form]")
	r.poll(`document.getElementById("live").textContent === "Changes discarded"`, "Discard says so")
	time.Sleep(1200 * time.Millisecond) // the check of the restored text answers after its delay; it must not replace the words
	r.poll(`document.getElementById("live").textContent === "Changes discarded" && document.getElementById("live").textContent.indexOf("No problems") < 0`, "the check result does not replace it")
}

func TestBrowserTheToastHoldsAnOutcomeOnlyAndNavigationNamesNoPageInIt(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	r.open("/entries?item=Dash")
	r.click("#nav a[href$='/pages']")
	r.poll(`document.getElementById("page-title").textContent === "Pages"`+settled, "arrived on Pages")
	r.poll(`getComputedStyle(document.getElementById("live")).position !== "fixed"`, "arriving shows no toast with the page name")
	var live int
	r.eval(`document.querySelectorAll("[aria-live], [role=status]").length`, &live)
	if live != 1 {
		t.Errorf("one live region, got %d", live)
	}
	r.open("/appearance")
	r.click("#mouse")
	r.poll(`getComputedStyle(document.getElementById("live")).position === "fixed" && document.getElementById("live").textContent.toLowerCase() === "settings saved"`, "an outcome shows once, as the page words it")
}

func TestBrowserOnlyDeletingUsesTheNativeConfirmAndNothingGuardsTheUnload(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(dashSeed)
	r.open("/entries?item=Dash")
	r.eval(`(function(){window.__asked=[];window.confirm=function(m){window.__asked.push(m);return false};return 0})()`, nil)
	r.typeInto("#f-description", "typed")
	r.click("#nav a[href$='/pages']")
	r.waitDialogOpen()
	r.click(`dialog#leave button[value="stay"]`)
	r.waitDialogClosed()
	r.click("button.act.danger")
	r.waitDialogOpen() // the edit is still unsaved: the page asks about that first
	r.click(`dialog#leave button[value="discard"]`)
	r.poll(`window.__asked.length === 1 && window.__asked[0].indexOf("Dash") >= 0`, "deleting asks once, natively")
	var guarded bool
	r.eval(`window.onbeforeunload !== null`, &guarded)
	if guarded {
		t.Error("nothing guards the unload")
	}
}

const rowsSeed = `{"entries":[{"name":"A","kind":"url","url":"https://a.example","group":"G1"},{"name":"B","kind":"url","url":"https://b.example","group":"G2"},{"name":"C","kind":"url","url":"https://c.example","group":"G3"}],"groups":[{"name":"G1"},{"name":"G2"},{"name":"G3"},{"name":"G4"}],"pages":[{"name":"P","groups":["G1","G2","G3"]}]}`

// focusRow puts the keyboard on a control of a row, the way tabbing to it does, then activates it.
func (r *browserRig) focusAndClick(sel string) {
	r.t.Helper()
	r.eval(fmt.Sprintf(`(function(){var e=document.querySelector(%q);e.focus();e.click();return 0})()`, sel), nil)
}

func rowName(n int) string {
	return fmt.Sprintf(`document.querySelector("#pg-rows > li:nth-child(%d) > span").firstChild.textContent.trim()`, n)
}

const activeLabel = `(document.activeElement.getAttribute("aria-label") || document.activeElement.id || document.activeElement.tagName)`

func TestBrowserFocusStaysOnTheControlUsedOrTheMovedRowInTheCardLists(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(rowsSeed)
	r.open("/pages?item=P")
	r.eval(`(function(){window.confirm=function(){return true};return 0})()`, nil)
	r.focusAndClick(`#pg-rows > li:nth-child(1) [data-dir="down"]`)
	r.poll(rowName(1)+` === "G2" && `+activeLabel+` === "Move G1 down"`+settled, "after Move down the focus is on the moved row's Move down")
	r.focusAndClick(`#pg-rows > li:nth-child(2) [data-dir="up"]`)
	r.poll(rowName(1)+` === "G1" && `+activeLabel+` === "Move G1 up"`+settled, "after Move up the focus is on the moved row's Move up")
	r.focusAndClick(`#pg-rows > li:nth-child(1) .danger`)
	r.poll(`document.querySelectorAll("#pg-rows > li").length === 2 && `+activeLabel+`.indexOf("Remove") === 0`+settled, "after Remove the focus is on a remove control of the list")
	r.eval(`document.getElementById("pg-add-group").value = "G4"`, nil)
	r.focusAndClick("#pg-add")
	r.poll(`document.querySelectorAll("#pg-rows > li").length === 3 && document.activeElement.id === "pg-add"`+settled, "after Add group the focus is on Add group")
	r.open("/groups?item=G1")
	r.eval(`(function(){window.confirm=function(){return true};return 0})()`, nil)
	r.eval(`(function(){var b=document.querySelector('#gadd-list input[value="B"]');if(b){b.checked=true}return 0})()`, nil)
	r.focusAndClick("#ge-add")
	r.poll(`document.querySelectorAll("#ge-rows > li").length === 2 && document.activeElement.id === "ge-add"`+settled, "after Add entries the focus is on Add entries")
}

func TestBrowserTheContextBoxesFollowTheRadioAndTheLayoutKeepsNamesWholeAndTheSidebarFull(t *testing.T) {
	r := startBrowser(t)
	r.seedFile(`{"entries":[{"name":"Prometheus-with-a-long-name","kind":"url","url":"https://a.example"}]}`)
	r.open("/entries?item=Prometheus-with-a-long-name")
	boxes := `Array.prototype.map.call(document.querySelectorAll('#f-showIn input[name="showIn"]'), function(c){return c.disabled}).join()`
	var got string
	r.eval(boxes, &got)
	if got != "true,true" {
		t.Fatalf("All contexts: the boxes are off: %s", got)
	}
	r.click(`#f-showIn input[value="only"]`)
	r.poll(boxes+` === "false,false"`, "Only these contexts turns the boxes on")
	r.click(`#f-showIn input[value="all"]`)
	r.poll(boxes+` === "true,true"`, "All contexts turns them off")
	var wide float64
	r.eval(`document.querySelector(".items li > a:first-child").getBoundingClientRect().width`, &wide)
	if wide < 140 {
		t.Errorf("the name column is %.0fpx wide, too narrow to keep a name whole", wide)
	}
	var kindInline bool
	r.eval(`(function(){var l=document.querySelector('label[for="f-kind"]').getBoundingClientRect(),b=document.querySelector('.labelrow button.info').getBoundingClientRect();return Math.abs((l.top+l.bottom)/2-(b.top+b.bottom)/2) < 12})()`, &kindInline)
	if !kindInline {
		t.Error("the Kind (i) sits on the label's line")
	}
	var reaches bool
	r.eval(`(function(){var n=document.getElementById("nav"),a=document.getElementById("app");var bg=getComputedStyle(a).backgroundImage;return bg.indexOf("linear-gradient")>=0 && a.getBoundingClientRect().bottom >= window.innerHeight})()`, &reaches)
	if !reaches {
		t.Error("the sidebar background runs the whole height of the page")
	}
}
