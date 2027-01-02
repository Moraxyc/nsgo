package syslocale

import "testing"

func TestEnvironmentIsABCP47Tag(t *testing.T) {
	for _, c := range []struct {
		name                         string
		all, messages, lang          string
		wantEnvironment, wantTermina string
	}{
		{name: "messages over the language", messages: "de_DE.UTF-8@euro", lang: "fr_FR.UTF-8", wantEnvironment: "de-DE", wantTermina: "de-DE"},
		{name: "all over the rest", all: "zh_Hans_CN", messages: "de_DE", lang: "fr_FR", wantEnvironment: "zh-Hans-CN", wantTermina: "zh-Hans-CN"},
		{name: "language alone", lang: "pt_BR", wantEnvironment: "pt-BR", wantTermina: "pt-BR"},
		{name: "modifier without an encoding", lang: "ca_ES@valencia", wantEnvironment: "ca-ES", wantTermina: "ca-ES"},
		{name: "C", all: "C.UTF-8", lang: "fr_FR", wantEnvironment: "C", wantTermina: "en"},
		{name: "none", wantTermina: "en"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("LC_ALL", c.all)
			t.Setenv("LC_MESSAGES", c.messages)
			t.Setenv("LANG", c.lang)
			if got := environment(); got != c.wantEnvironment {
				t.Errorf("environment = %q, want %q", got, c.wantEnvironment)
			}
			if got := Terminal(); got != c.wantTermina {
				t.Errorf("Terminal = %q, want %q", got, c.wantTermina)
			}
		})
	}
}
