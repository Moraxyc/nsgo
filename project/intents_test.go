package project

import (
	"fmt"
	"strings"
	"testing"
)

func TestIntentsValidation(t *testing.T) {
	load := func(intents string) error {
		_, err := loadConfigYAML(t, "name: App\nid: dev.example.app\nurl_schemes: [example]\nintents: "+intents+"\n")
		return err
	}
	if err := load(`
- id: start
  title: Start a task
  icon: plus.message
  phrases: ["Start a task in {app}"]
  link: example://start?text={text}
  parameters: [{name: text, title: "What should be done?"}]
- {id: waiting, title: What is waiting}`); err != nil {
		t.Fatal(err)
	}
	for bad, want := range map[string]string{
		`[{title: A}]`:                                  "intents[0].id",
		`[{id: a}]`:                                     "intents[0].title",
		`[{id: a, title: A}, {id: a, title: B}]`:        "twice",
		`[{id: a, title: A, icon: a b}]`:                "icon",
		`[{id: a, title: A, phrases: [Go on]}]`:         "name the app once",
		`[{id: a, title: A, phrases: ["{app} {app}"]}]`: "name the app once",
		`[{id: a, title: A, link: "example:{b}"}]`:      "no parameter",
		`[{id: a, title: A, link: "other://a"}]`:        "url_schemes",
		`[{id: a, title: A, link: "example://a", parameters: [{name: b, title: B}]}]`: "does not name {b}",
		`[{id: a, title: A, parameters: [{name: b}]}]`:                                "parameters[0].title",
		`[{id: a, title: A, parameters: [{name: 1b, title: B}]}]`:                     "not a parameter name",
		`[{id: a, title: A, parameters: [{name: b, title: B}, {name: b, title: B}]}]`: "listed twice",
	} {
		if err := load(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", bad, err, want)
		}
	}
	var many strings.Builder
	for i := range maxAppShortcuts + 1 {
		fmt.Fprintf(&many, "- {id: a%d, title: A, phrases: [\"Go %d in {app}\"]}\n", i, i)
	}
	if err := load(many.String()); err == nil {
		t.Errorf("takes %d App Shortcuts", maxAppShortcuts+1)
	}
}
