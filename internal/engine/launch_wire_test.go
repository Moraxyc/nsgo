package engine

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestLaunchJSONRoundTrip(t *testing.T) {
	want := Launch{
		Files: []string{"/tmp/hello \"world\".txt", `C:\Users\demo\line1\nline2.md`},
		Links: []string{"nsgo://open?a=1&b=%20", "https://example.com/😀"},
		Data:  []byte{0x00, 0x01, 0xff, 0xfe, '{', '"', 'd', 'i', 'r', '"', ':', '"', '/', 'a', ' ', 'b', '/', 0xe6, 0x97, 0xa5, '"', '}'},
		Token: "nsgo-1_TIME42",
	}
	raw := MarshalLaunchJSON(want, "New\tWindow")
	got, task, err := UnmarshalLaunchJSON(raw)
	if err != nil {
		t.Fatalf("UnmarshalLaunchJSON(%s): %v", raw, err)
	}
	if !slices.Equal(got.Files, want.Files) || !slices.Equal(got.Links, want.Links) || !bytes.Equal(got.Data, want.Data) || got.Token != want.Token || task != "New\tWindow" {
		t.Fatalf("round trip = (%+v, %q), want (%+v, %q)", got, task, want, "New\tWindow")
	}

	// Wire format must stay interoperable with encoding/json on Launch.
	var stdLaunch Launch
	if err := json.Unmarshal(raw, &stdLaunch); err != nil {
		t.Fatalf("encoding/json.Unmarshal(%s): %v", raw, err)
	}
	if !slices.Equal(stdLaunch.Files, want.Files) || !slices.Equal(stdLaunch.Links, want.Links) || !bytes.Equal(stdLaunch.Data, want.Data) || stdLaunch.Token != want.Token {
		t.Fatalf("encoding/json decoded = %+v, want %+v", stdLaunch, want)
	}
	stdRaw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("encoding/json.Marshal: %v", err)
	}
	fromStd, task, err := UnmarshalLaunchJSON(stdRaw)
	if err != nil || task != "" || !slices.Equal(fromStd.Files, want.Files) || !slices.Equal(fromStd.Links, want.Links) || !bytes.Equal(fromStd.Data, want.Data) {
		t.Fatalf("UnmarshalLaunchJSON(encoding/json) = (%+v, %q, %v), want %+v", fromStd, task, err, want)
	}

	empty, task, err := UnmarshalLaunchJSON([]byte(`{"Files":null,"Links":[],"Data":null,"unknown":{"nested":[1,true]}}`))
	if err != nil || len(empty.Files) != 0 || len(empty.Links) != 0 || len(empty.Data) != 0 || task != "" {
		t.Fatalf("empty decode = (%+v, %q, %v)", empty, task, err)
	}

	emptyStr, _, err := UnmarshalLaunchJSON([]byte(`{"data":""}`))
	if err != nil || len(emptyStr.Data) != 0 {
		t.Fatalf("empty data string decode = (%+v, %v)", emptyStr, err)
	}

	if _, _, err := UnmarshalLaunchJSON([]byte(`{"data":"not-valid-base64!!!"}`)); err == nil {
		t.Fatal("invalid base64 decoded without error")
	}
}

func TestLaunchAtLoginKeepsExplicitActions(t *testing.T) {
	for _, l := range []Launch{
		{Files: []string{"note.txt"}}, {Links: []string{"app://open"}}, {Data: []byte("open")},
	} {
		l.AtLogin = true
		data := MarshalLaunchJSON(l, "task")
		var std Launch
		if err := json.Unmarshal(data, &std); err != nil || !std.AtLogin || std.LoginOnly() {
			t.Fatalf("encoding/json: %s decoded as %+v, %v", data, std, err)
		}
		got, task, err := UnmarshalLaunchJSON(data)
		if err != nil || !got.AtLogin || got.LoginOnly() || task != "task" {
			t.Fatalf("handoff %s decoded as %+v, %q, %v", data, got, task, err)
		}
	}
	if l, _, err := UnmarshalLaunchJSON([]byte(`{"atLogin":false}`)); err != nil || l.AtLogin {
		t.Errorf("explicit false: %+v, %v", l, err)
	}
	if _, _, err := UnmarshalLaunchJSON([]byte(`{"atLogin":"true"}`)); err == nil {
		t.Error("accepted a string as a login flag")
	}
}
