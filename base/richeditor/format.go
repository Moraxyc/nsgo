package richeditor

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
)

// NodeJSON is a node in ProseMirror's JSON shape, which Tiptap's documents
// have too.
func NodeJSON(n *Node) map[string]any {
	out := map[string]any{"type": n.Type.Name}
	if len(n.Attrs) > 0 {
		out["attrs"] = maps.Clone(n.Attrs)
	}
	if n.IsText() {
		out["text"] = n.Text
	}
	if n.Content.Size > 0 {
		kids := make([]any, n.ChildCount())
		for i, c := range n.Content.Content {
			kids[i] = NodeJSON(c)
		}
		out["content"] = kids
	}
	if len(n.Marks) > 0 {
		marks := make([]any, len(n.Marks))
		for i, m := range n.Marks {
			mj := map[string]any{"type": m.Type.Name}
			if len(m.Attrs) > 0 {
				mj["attrs"] = maps.Clone(m.Attrs)
			}
			marks[i] = mj
		}
		out["marks"] = marks
	}
	return out
}

func makeJSONMark(s *Schema, mn string, attrs map[string]any) (*Mark, error) {
	t := s.Marks[mn]
	if t == nil {
		return nil, fmt.Errorf("richeditor: unknown mark type %q", mn)
	}
	if len(t.Spec.Attrs) == 0 && len(attrs) == 0 && t.instance != nil {
		return t.instance, nil
	}
	if attrs == nil && t.instance == nil {
		return nil, fmt.Errorf("richeditor: mark %q needs attributes", mn)
	}
	m, err := computeAttrs(t.Spec.Attrs, attrs)
	if err != nil {
		return nil, fmt.Errorf("richeditor: %w", err)
	}
	if err := checkAttrs(t.Spec.Attrs, m, "mark", t.Name); err != nil {
		return nil, fmt.Errorf("richeditor: %w", err)
	}
	return &Mark{Type: t, Attrs: m}, nil
}

// NodeFromJSON reads a node of s, checking only what it needs to.
func NodeFromJSON(s *Schema, v map[string]any) (*Node, error) {
	name, _ := v["type"].(string)
	var marks []*Mark
	if raw, ok := v["marks"].([]any); ok && len(raw) > 0 {
		marks = make([]*Mark, 0, len(raw))
		for _, r := range raw {
			mj, _ := r.(map[string]any)
			mn, _ := mj["type"].(string)
			attrs, _ := mj["attrs"].(map[string]any)
			mark, err := makeJSONMark(s, mn, attrs)
			if err != nil {
				return nil, err
			}
			marks = append(marks, mark)
		}
	}
	if name == "text" {
		text, _ := v["text"].(string)
		if text == "" {
			return nil, errors.New("richeditor: empty text nodes are not allowed")
		}
		return s.Text(text, marks...), nil
	}
	t := s.Nodes[name]
	if t == nil {
		return nil, fmt.Errorf("richeditor: unknown node type %q", name)
	}
	var kids []*Node
	if raw, ok := v["content"].([]any); ok && len(raw) > 0 {
		kids = make([]*Node, 0, len(raw))
		for _, r := range raw {
			c, _ := r.(map[string]any)
			n, err := NodeFromJSON(s, c)
			if err != nil {
				return nil, err
			}
			kids = append(kids, n)
		}
	}
	attrs, _ := v["attrs"].(map[string]any)
	var computed Attrs
	if len(t.attrs) == 0 && len(attrs) == 0 && t.defaults != nil {
		computed = t.defaults
	} else {
		var err error
		computed, err = computeAttrs(t.attrs, attrs)
		if err != nil {
			return nil, fmt.Errorf("richeditor: %w", err)
		}
		if err := checkAttrs(t.attrs, computed, "node", t.Name); err != nil {
			return nil, fmt.Errorf("richeditor: %w", err)
		}
	}
	return &Node{Type: t, Attrs: computed, Content: FragmentFrom(kids...), Marks: markSetFrom(marks)}, nil
}

type rawJSONMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

type rawJSONNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Content []rawJSONNode  `json:"content"`
	Marks   []rawJSONMark  `json:"marks"`
}

func nodeFromRawJSON(s *Schema, raw *rawJSONNode) (*Node, error) {
	var marks []*Mark
	if len(raw.Marks) > 0 {
		marks = make([]*Mark, 0, len(raw.Marks))
		for i := range raw.Marks {
			rm := &raw.Marks[i]
			mark, err := makeJSONMark(s, rm.Type, rm.Attrs)
			if err != nil {
				return nil, err
			}
			marks = append(marks, mark)
		}
	}
	if raw.Type == "text" {
		if raw.Text == "" {
			return nil, errors.New("richeditor: empty text nodes are not allowed")
		}
		return s.Text(raw.Text, marks...), nil
	}
	t := s.Nodes[raw.Type]
	if t == nil {
		return nil, fmt.Errorf("richeditor: unknown node type %q", raw.Type)
	}
	var kids []*Node
	if len(raw.Content) > 0 {
		kids = make([]*Node, 0, len(raw.Content))
		for i := range raw.Content {
			n, err := nodeFromRawJSON(s, &raw.Content[i])
			if err != nil {
				return nil, err
			}
			kids = append(kids, n)
		}
	}
	var computed Attrs
	if len(t.attrs) == 0 && len(raw.Attrs) == 0 && t.defaults != nil {
		computed = t.defaults
	} else {
		var err error
		computed, err = computeAttrs(t.attrs, raw.Attrs)
		if err != nil {
			return nil, fmt.Errorf("richeditor: %w", err)
		}
		if err := checkAttrs(t.attrs, computed, "node", t.Name); err != nil {
			return nil, fmt.Errorf("richeditor: %w", err)
		}
	}
	return &Node{Type: t, Attrs: computed, Content: FragmentFrom(kids...), Marks: markSetFrom(marks)}, nil
}

// DocFromJSONString reads a document from JSON and checks it.
func DocFromJSONString(s *Schema, text string) (*Node, error) {
	var raw rawJSONNode
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, err
	}
	doc, err := nodeFromRawJSON(s, &raw)
	if err != nil {
		return nil, err
	}
	return doc, doc.Check()
}

type jsonMark struct {
	Attrs Attrs  `json:"attrs,omitempty"`
	Type  string `json:"type"`
}

type jsonNode struct {
	Attrs   Attrs      `json:"attrs,omitempty"`
	Content []jsonNode `json:"content,omitempty"`
	Marks   []jsonMark `json:"marks,omitempty"`
	Text    string     `json:"text,omitempty"`
	Type    string     `json:"type"`
}

// DocJSONString writes a document as JSON.
func DocJSONString(n *Node) string {
	nodesCount, marksCount := countJSONItems(n)
	nodeArena := make([]jsonNode, 0, nodesCount)
	var markArena []jsonMark
	if marksCount > 0 {
		markArena = make([]jsonMark, 0, marksCount)
	}
	root := buildJSONNode(n, &nodeArena, &markArena)
	buf, err := json.Marshal(&root)
	if err != nil {
		return ""
	}
	return string(buf)
}

func countJSONItems(n *Node) (nodes, marks int) {
	marks = len(n.Marks)
	if n.Content != nil && n.Content.Size > 0 {
		nodes = len(n.Content.Content)
		for _, c := range n.Content.Content {
			cn, cm := countJSONItems(c)
			nodes += cn
			marks += cm
		}
	}
	return nodes, marks
}

func buildJSONNode(n *Node, nodeArena *[]jsonNode, markArena *[]jsonMark) jsonNode {
	out := jsonNode{Type: n.Type.Name}
	if len(n.Attrs) > 0 {
		out.Attrs = n.Attrs
	}
	if n.IsText() {
		out.Text = n.Text
	}
	if len(n.Marks) > 0 {
		start := len(*markArena)
		for _, m := range n.Marks {
			jm := jsonMark{Type: m.Type.Name}
			if len(m.Attrs) > 0 {
				jm.Attrs = m.Attrs
			}
			*markArena = append(*markArena, jm)
		}
		out.Marks = (*markArena)[start:len(*markArena):len(*markArena)]
	}
	if n.Content != nil && n.Content.Size > 0 {
		kids := n.Content.Content
		start := len(*nodeArena)
		*nodeArena = (*nodeArena)[:start+len(kids)]
		for i, c := range kids {
			(*nodeArena)[start+i] = buildJSONNode(c, nodeArena, markArena)
		}
		out.Content = (*nodeArena)[start : start+len(kids) : start+len(kids)]
	}
	return out
}

// PlainText is a document's text, a blank line between its blocks, a table's
// rows as lines of tab-separated cells.
func PlainText(doc *Node) string {
	var b strings.Builder
	writePlain(&b, doc.Content, "\n\n")
	return b.String()
}

func writePlain(b *strings.Builder, f *Fragment, sep string) {
	for i, n := range f.Content {
		if i > 0 {
			b.WriteString(sep)
		}
		switch {
		case n.IsTextblock():
			b.WriteString(n.Content.TextBetween(0, n.Content.Size, "", ""))
		case tableRole(n.Type) == "table":
			writePlain(b, n.Content, "\n")
		case tableRole(n.Type) == "row":
			writePlain(b, n.Content, "\t")
		case n.IsLeaf():
			if n.Type.Spec.LeafText != nil {
				b.WriteString(n.Type.Spec.LeafText(n))
			}
		case isListType(n.Type):
			writePlain(b, n.Content, "\n")
		default:
			writePlain(b, n.Content, "\n")
		}
	}
}

// SliceToText returns the default plain text for a copied slice.
func SliceToText(s *Slice) string {
	return PlainText(&Node{Content: s.Content, Type: &NodeType{}})
}

// SliceFromText is pasted text as a slice: lines of the default block, a
// paragraph per run, in code as the text it is.
func SliceFromText(s *Schema, text string, r *ResolvedPos) *Slice {
	var marks []*Mark
	if r != nil {
		marks = r.MarksHere()
	}
	return sliceFromTextWithMarks(s, text, r, marks)
}

func sliceFromTextWithMarks(s *Schema, text string, r *ResolvedPos, marks []*Mark) *Slice {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if r != nil && r.Parent().Type.Spec.Code {
		if text == "" {
			return EmptySlice
		}
		return NewSlice(FragmentFrom(s.Text(text)), 0, 0)
	}
	block := s.DefaultBlock()
	var nodes []*Node
	for line := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		var content *Fragment
		if line != "" {
			content = FragmentFrom(s.Text(line, marks...))
		}
		nodes = append(nodes, block.Create(nil, content, nil))
	}
	if len(nodes) == 0 {
		return EmptySlice
	}
	return MaxOpen(FragmentFrom(nodes...), false)
}
