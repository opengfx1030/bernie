package dashboard

import (
	"net/http"
	"os"
	"strings"
	"testing"
)

// tabOrder is the order of the rail: Dashboard (the landing tab), Host Check,
// Chat, Benchmarks and Recipes & Tuning.
var tabOrder = []string{"dashboard", "check", "chat", "benchmark", "recipes"}

// tabFiles are key lazy-loaded assets referenced by the manifest in js/boot.js.
var tabFiles = []string{
	"views/dashboard/plx.js",
	"views/topology/matrix.js",
	"views/topology/links.js",
	"views/topology/checklist.js",
	"views/topology/advanced.js",
	"views/topology/topology.css",
	"views/fleet/fleet.js",
	"views/check/check.js",
	"views/chat/chat.js",
	"views/chat/chat.css",
	"views/benchmark/tools.js",
	"views/benchmark/tools_viz.js",
	"views/quality/quality.js",
	"views/recipes/recipes_tab.js",
	"views/logs/logs.js",
	"views/advanced/power.js",
}

// The rail holds the five tabs in order, and the page holds one panel for each.
func TestTheRailHoldsTheFiveTabs(t *testing.T) {
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	w := do(t, h, "GET", "/", map[string]string{"Host": "127.0.0.1:7860"})
	if w.Code != http.StatusOK {
		t.Fatalf("GET /: %d", w.Code)
	}
	body := w.Body.String()
	last := -1
	for _, tab := range tabOrder {
		at := strings.Index(body, `data-tab="`+tab+`"`)
		if at < 0 {
			t.Fatalf("the rail has no %s tab", tab)
		}
		if at < last {
			t.Errorf("the %s tab is out of the order of the rail", tab)
		}
		last = at
		if !strings.Contains(body, `data-tab-panel="`+tab+`"`) {
			t.Errorf("the page has no panel for the %s tab", tab)
		}
	}
}

// The manifest names the files of the tabs and the server serves them.
func TestTheShellServesTheFilesOfTheTabs(t *testing.T) {
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	boot := do(t, h, "GET", "/js/boot.js", map[string]string{"Host": "127.0.0.1:7860"})
	if boot.Code != http.StatusOK {
		t.Fatalf("GET /js/boot.js: %d", boot.Code)
	}
	manifest := boot.Body.String()
	for _, file := range tabFiles {
		if !strings.Contains(manifest, file) {
			t.Errorf("the manifest does not name %s", file)
		}
		r := do(t, h, "GET", "/"+file, map[string]string{"Host": "127.0.0.1:7860"})
		if r.Code != http.StatusOK {
			t.Errorf("GET /%s: %d", file, r.Code)
		}
	}
}

// Every rail tab has a panel, a route, a script bundle and a row in the README.
func TestEveryRailTabHasItsContract(t *testing.T) {
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	page := do(t, h, "GET", "/", map[string]string{"Host": "127.0.0.1:7860"})
	boot := do(t, h, "GET", "/js/boot.js", map[string]string{"Host": "127.0.0.1:7860"})
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	views := map[string]string{
		"dashboard": "viewDashboard", "check": "viewCheck", "chat": "viewChat",
		"benchmark": "viewBenchmark", "recipes": "viewRecipes",
	}
	labels := map[string]string{
		"dashboard": "Dashboard", "check": "Host Check", "chat": "Chat",
		"benchmark": "Benchmarks", "recipes": "Recipes & Tuning",
	}
	for _, tab := range tabOrder {
		t.Run(tab, func(t *testing.T) {
			if !strings.Contains(page.Body.String(), `data-tab-panel="`+tab+`"`) {
				t.Error("the page has no panel")
			}
			if !strings.Contains(boot.Body.String(), tab+`: "`+views[tab]+`"`) {
				t.Error("the router has no route")
			}
			if !strings.Contains(boot.Body.String(), tab+": [") {
				t.Error("the manifest has no script bundle")
			}
			if !strings.Contains(string(readme), "| "+labels[tab]+" |") {
				t.Error("the README has no tab row")
			}
		})
	}
}

// Legacy hashes route cleanly onto the five consolidated menus.
func TestOldRoutesAliasToFiveTabs(t *testing.T) {
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	boot := do(t, h, "GET", "/js/boot.js", map[string]string{"Host": "127.0.0.1:7860"})
	body := boot.Body.String()
	for _, want := range []string{
		`topology: ["dashboard", "topology"]`,
		`fleet: ["dashboard", "fleet"]`,
		`setup: ["check", ""]`,
		`quality: ["benchmark", "quality"]`,
		`logs: ["recipes", "logs"]`,
		`advanced: ["recipes", "tuning"]`,
		`classic: ["recipes", "tuning"]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("OLD_ROUTES missing %s", want)
		}
	}
}

// The theme of the page is a three-state control in words: Auto, Dark and Light.
func TestTheThemeHasThreeChoicesInWords(t *testing.T) {
	h := newServer(Options{Listen: "127.0.0.1:7860"}).handler()
	w := do(t, h, "GET", "/", map[string]string{"Host": "127.0.0.1:7860"})
	if w.Code != http.StatusOK {
		t.Fatalf("GET /: %d", w.Code)
	}
	page := w.Body.String()
	for _, choice := range []string{"auto", "dark", "light"} {
		if !strings.Contains(page, `data-theme-choice="`+choice+`"`) {
			t.Errorf("the theme control has no %s choice", choice)
		}
	}
	for _, word := range []string{">Auto<", ">Dark<", ">Light<"} {
		if !strings.Contains(page, word) {
			t.Errorf("the theme control does not say %s", word)
		}
	}
	if !strings.Contains(page, `data-theme-choice="auto" aria-pressed="true"`) {
		t.Error("the theme does not start on Auto")
	}
	if !strings.Contains(page, `id="themeLive"`) || !strings.Contains(page, `aria-live="polite"`) {
		t.Error("the theme choice is not announced")
	}
	end := strings.Index(page, "</head>")
	if end < 0 {
		t.Fatal("the page has no head")
	}
	head := page[:end]
	at := strings.Index(head, `<script src="js/theme.js">`)
	if at < 0 {
		t.Fatal("the theme script is not in the head of the page")
	}
	if at > strings.Index(head, `rel="stylesheet"`) {
		t.Error("the theme script comes after the stylesheets: the page would flash")
	}
	js := do(t, h, "GET", "/js/theme.js", map[string]string{"Host": "127.0.0.1:7860"})
	if js.Code != http.StatusOK {
		t.Fatalf("GET /js/theme.js: %d", js.Code)
	}
	for _, want := range []string{`"auto", "dark", "light"`, "prefers-color-scheme: dark", "bernie.theme"} {
		if !strings.Contains(js.Body.String(), want) {
			t.Errorf("js/theme.js does not hold %q", want)
		}
	}
}
