package engine

import (
	"bytes"
	"encoding/json"
	"errors"
)

// MaxLaunchPayload is the maximum size in bytes of a single-instance launch
// JSON payload handed off between processes on Windows and Unix.
const MaxLaunchPayload = 1 << 20

type launchWire struct {
	Files   []string `json:"files,omitempty"`
	Links   []string `json:"links,omitempty"`
	Data    []byte   `json:"data,omitempty"`
	Token   string   `json:"token,omitempty"`
	AtLogin bool     `json:"atLogin,omitempty"`
	Task    string   `json:"task,omitempty"`
}

// MarshalLaunchJSON encodes l (plus an optional Windows jump-list task) as a
// JSON object matching Launch with an optional "task" field.
func MarshalLaunchJSON(l Launch, task string) []byte {
	b, _ := json.Marshal(launchWire{
		Files:   l.Files,
		Links:   l.Links,
		Data:    l.Data,
		Token:   l.Token,
		AtLogin: l.AtLogin,
		Task:    task,
	})
	return b
}

// UnmarshalLaunchJSON decodes a JSON object produced by MarshalLaunchJSON
// (or encoding/json on Launch / Windows launch).
func UnmarshalLaunchJSON(data []byte) (l Launch, task string, err error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return l, "", errors.New("launch json: expected '{'")
	}
	var w launchWire
	if err := json.Unmarshal(trimmed, &w); err != nil {
		return l, "", err
	}
	if len(w.Data) == 0 {
		w.Data = nil
	}
	return Launch{
		Files:   w.Files,
		Links:   w.Links,
		Data:    w.Data,
		Token:   w.Token,
		AtLogin: w.AtLogin,
	}, w.Task, nil
}
