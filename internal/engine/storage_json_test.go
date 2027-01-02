package engine

import (
	"encoding/json"
	"maps"
	"testing"
)

func TestStringMapJSONRoundTrip(t *testing.T) {
	cases := []map[string]string{
		{},
		{"a": "1"},
		{"b": "two", "a": "one", "c": ""},
		{
			"quotes":   `hello "world" \ /`,
			"controls": "line1\nline2\r\t\b\f\x00\x1f",
			"unicode":  "你好世界 🚀 café \u2028\u2029",
			"empty":    "",
		},
	}
	for _, want := range cases {
		raw := encodeStringMap(want)
		// Must be valid JSON matching encoding/json's output.
		var std map[string]string
		if err := json.Unmarshal(raw, &std); err != nil {
			t.Fatalf("encodeStringMap(%v) produced invalid JSON %q: %v", want, raw, err)
		}
		if !maps.Equal(std, want) {
			t.Fatalf("std unmarshal mismatch: got %v, want %v", std, want)
		}
		got, err := decodeStringMap(raw)
		if err != nil {
			t.Fatalf("decodeStringMap(%q): %v", raw, err)
		}
		if !maps.Equal(got, want) {
			t.Fatalf("round-trip mismatch: got %v, want %v", got, want)
		}
	}
}

func TestDecodeStringMapSurrogatesAndWhitespace(t *testing.T) {
	raw := []byte(" \n\t { \"emoji\" : \"\\uD83D\\uDE80\" , \"esc\" : \"\\/\\b\\f\\n\\r\\t\\\"\\\\\" } \n ")
	got, err := decodeStringMap(raw)
	if err != nil {
		t.Fatalf("decodeStringMap: %v", err)
	}
	if got["emoji"] != "🚀" {
		t.Fatalf("emoji = %q, want 🚀", got["emoji"])
	}
	if got["esc"] != "/\b\f\n\r\t\"\\" {
		t.Fatalf("esc = %q", got["esc"])
	}
}

func TestDecodeStringMapErrors(t *testing.T) {
	for _, bad := range []string{
		"",
		"[]",
		`{"a": 1}`,
		`{"a": null}`,
		`{"a": "b",}`,
		`{"a": "unterminated`,
		`{"a": "\x20"}`,
		`{"a": "b"} extra`,
	} {
		if _, err := decodeStringMap([]byte(bad)); err == nil {
			t.Errorf("decodeStringMap(%q) succeeded, want error", bad)
		}
	}
}

func TestDecodeChangeAndMapNullHandling(t *testing.T) {
	got, err := decodeStringMap([]byte("null"))
	if err != nil || got != nil {
		t.Fatalf("decodeStringMap(null) = (%v, %v), want (nil, nil)", got, err)
	}
	got, err = decodeStringMap([]byte(`{"null-key":"value-with-null"}`))
	if err != nil || got["null-key"] != "value-with-null" {
		t.Fatalf("decodeStringMap(literal null substring) = (%v, %v)", got, err)
	}

	log := []byte("[\"set\",\"a\",\"1\"]\n[\"set\",null,\"2\"]\n[\"set\",\"null-k\",\"null-v\"]\n[\"remove\",null]\nnull\n[\"clear\"]\n[\"set\",\"b\",\"ok\"]\n")
	entries := map[string]string{}
	end, damaged := replayLog(entries, log)
	if !damaged {
		t.Fatalf("expected damaged=true for null log fields")
	}
	if int(end) != len(log) {
		t.Fatalf("end = %d, want %d", end, len(log))
	}
	if len(entries) != 1 || entries["b"] != "ok" {
		t.Fatalf("entries = %v, want map[b:ok]", entries)
	}
}
