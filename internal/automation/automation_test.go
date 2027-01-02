package automation

import (
	"encoding/json"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	// Window 0, the app's own, survives as a window named.
	answer, window := 1, uint32(0)
	params, _ := json.Marshal(AlertParams{Window: &window, Answer: &answer})
	data, err := json.Marshal(Request{ID: 7, Method: Alert, Params: params})
	if err != nil {
		t.Fatal(err)
	}
	var req Request
	if err := json.Unmarshal(data, &req); err != nil {
		t.Fatal(err)
	}
	var got AlertParams
	if err := json.Unmarshal(req.Params, &got); err != nil {
		t.Fatal(err)
	}
	if req.ID != 7 || req.Method != Alert || got.Window == nil || *got.Window != 0 || got.Answer == nil || *got.Answer != 1 {
		t.Errorf("round trip: %+v %+v", req, got)
	}
}

func TestReply(t *testing.T) {
	a := Reply(3, StepResult{Settled: true}, nil)
	var r StepResult
	if a.ID != 3 || a.Error != nil || json.Unmarshal(a.Result, &r) != nil || !r.Settled {
		t.Errorf("reply: %+v", a)
	}
	a = Reply(4, nil, Errorf(NoMatch, "no view matches %q", "id:x"))
	if a.Error == nil || a.Error.Error() != `no_match: no view matches "id:x"` || a.Result != nil {
		t.Errorf("error reply: %+v", a)
	}
}

func TestEveryMethodHasParams(t *testing.T) {
	for _, m := range []string{Windows, Snapshot, Find, Press, Type, Key, Scroll, Drag, Hover, Menu, Alert, Wait, Screenshot, Status, Logs, Reload, Record, Export, SelectTab} {
		if Params[m] == nil {
			t.Errorf("%s has no params type", m)
		}
	}
	if len(Params) != 19 {
		t.Errorf("%d params types for 19 methods", len(Params))
	}
}

func TestWindowGraphRoundTrip(t *testing.T) {
	data, err := json.Marshal(WindowsResult{Windows: []Window{
		{ID: 1, Graph: 2, Title: "First", Kind: "window", Width: 300, Height: 200},
		{ID: 2, Title: "Plain", Kind: "window", Width: 300, Height: 200, Default: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var got WindowsResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Windows) != 2 || got.Windows[0].Graph != 2 || got.Windows[1].Graph != 0 {
		t.Fatalf("round trip: %+v (%s)", got, data)
	}
}

func TestValidateAppResource(t *testing.T) {
	for _, valid := range []AppResource{
		{URI: "app://skill", Name: "skill", Description: "Instructions", MIMEType: "text/markdown"},
		{URI: "file:///tmp/state.json", Name: "state"},
		{URI: "nsgo:info", Name: "info"},
	} {
		if err := ValidateAppResource(valid); err != nil {
			t.Errorf("ValidateAppResource(%+v) = %v, want nil", valid, err)
		}
	}
	for _, invalid := range []AppResource{
		{URI: "", Name: "empty"},
		{URI: "/relative/path", Name: "rel"},
		{URI: "plain", Name: "plain"},
		{URI: "app:", Name: "no-body"},
		{URI: "://bad", Name: "bad"},
		{URI: " app://spaced", Name: "spaced"},
		{URI: "app://valid", Name: ""},
		{URI: "app://valid", Name: "   "},
	} {
		if err := ValidateAppResource(invalid); err == nil {
			t.Errorf("ValidateAppResource(%+v) = nil, want error", invalid)
		}
	}
}

func TestAppResourceContentRoundTrip(t *testing.T) {
	cases := []struct {
		name    string
		in      AppResourceContent
		wantNil bool
	}{
		{name: "text", in: AppResourceContent{URI: "app://doc", MIMEType: "text/plain", Text: "hello"}, wantNil: true},
		{name: "empty-text", in: AppResourceContent{URI: "app://empty", MIMEType: "text/plain", Text: ""}, wantNil: true},
		{name: "blob", in: AppResourceContent{URI: "app://bin", MIMEType: "application/octet-stream", Blob: []byte{1, 2, 3}}, wantNil: false},
		{name: "empty-blob", in: AppResourceContent{URI: "app://empty-bin", MIMEType: "application/octet-stream", Blob: []byte{}}, wantNil: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			var got AppResourceContent
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			if got.URI != tc.in.URI || got.MIMEType != tc.in.MIMEType || got.Text != tc.in.Text || (got.Blob == nil) != tc.wantNil || string(got.Blob) != string(tc.in.Blob) {
				t.Fatalf("round trip: got %+v (blob nil=%v), want %+v (raw %s)", got, got.Blob == nil, tc.in, data)
			}
		})
	}
}
