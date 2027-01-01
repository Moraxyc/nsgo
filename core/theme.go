package core

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core/internal/parse"
	"github.com/nsgo-dev/nsgo/internal/driver"
)

// Palette is a theme's colors in one appearance. Its roles are NSGo's;
// Colors holds the ones a component library or an app adds, by name.
type Palette struct {
	// Background is the page; Surface a card or control on it, under
	// the pointer and held down.
	Background, Surface, SurfaceHover, SurfacePressed Color
	Border                                            Color
	Text, TextMuted                                   Color
	// Accent is the accent fill, AccentText what is drawn on it.
	Accent, AccentHover, AccentPressed, AccentText Color
	Danger, Warning, Success                       Color
	// Selection is selected text's, Focus a focus ring's and Scrollbar a
	// scroll indicator's.
	Selection, Focus, Scrollbar Color
	// Colors are roles by name past the ones above, such as "inset".
	Colors map[string]Color
}

// rolePtrByID returns the Palette field pointer for a built-in driver palette
// role ID, or nil.
func (p *Palette) rolePtrByID(r uint8) *Color {
	switch r {
	case driver.PaletteRoleBackground:
		return &p.Background
	case driver.PaletteRoleSurface:
		return &p.Surface
	case driver.PaletteRoleSurfaceHover:
		return &p.SurfaceHover
	case driver.PaletteRoleSurfacePressed:
		return &p.SurfacePressed
	case driver.PaletteRoleBorder:
		return &p.Border
	case driver.PaletteRoleText:
		return &p.Text
	case driver.PaletteRoleTextMuted:
		return &p.TextMuted
	case driver.PaletteRoleAccent:
		return &p.Accent
	case driver.PaletteRoleAccentHover:
		return &p.AccentHover
	case driver.PaletteRoleAccentPressed:
		return &p.AccentPressed
	case driver.PaletteRoleAccentText:
		return &p.AccentText
	case driver.PaletteRoleDanger:
		return &p.Danger
	case driver.PaletteRoleWarning:
		return &p.Warning
	case driver.PaletteRoleSuccess:
		return &p.Success
	case driver.PaletteRoleSelection:
		return &p.Selection
	case driver.PaletteRoleFocus:
		return &p.Focus
	case driver.PaletteRoleScrollbar:
		return &p.Scrollbar
	}
	return nil
}

// rolePtr returns the Palette field pointer for a role name in lower camel case, or nil.
func (p *Palette) rolePtr(name string) *Color {
	return p.rolePtrByID(driver.PaletteRoleByName(name))
}

func isPaletteRole(name string) bool {
	return driver.PaletteRoleByName(name) != 0
}

// Color returns the role named name: a field's name in lower camel case
// ("surfaceHover") or one of Colors, and whether the palette has it.
func (p *Palette) Color(name string) (Color, bool) {
	if ptr := p.rolePtr(name); ptr != nil {
		return *ptr, true
	}
	c, ok := p.Colors[name]
	return c, ok
}

// paletteLookup adapts *Palette to driver.ColorLookup without adding an
// internal lookup method to Palette's public API.
type paletteLookup Palette

func (p *paletteLookup) LookupColorRole(role uint8, name string) Color {
	if p == nil {
		return 0
	}
	pal := (*Palette)(p)
	if role != 0 {
		if ptr := pal.rolePtrByID(role); ptr != nil {
			return *ptr
		}
		return 0
	}
	if name != "" {
		if c, ok := pal.Color(name); ok {
			return c
		}
	}
	return 0
}

func (p *Palette) lookup() driver.ColorLookup {
	if p == nil {
		return nil
	}
	return (*paletteLookup)(p)
}

func samePalette(a, b *Palette) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.Background == b.Background && a.Surface == b.Surface &&
		a.SurfaceHover == b.SurfaceHover && a.SurfacePressed == b.SurfacePressed &&
		a.Border == b.Border && a.Text == b.Text && a.TextMuted == b.TextMuted &&
		a.Accent == b.Accent && a.AccentHover == b.AccentHover &&
		a.AccentPressed == b.AccentPressed && a.AccentText == b.AccentText &&
		a.Danger == b.Danger && a.Warning == b.Warning && a.Success == b.Success &&
		a.Selection == b.Selection && a.Focus == b.Focus && a.Scrollbar == b.Scrollbar &&
		maps.Equal(a.Colors, b.Colors)
}

// ColorNames are the names Color takes: the roles' and Colors', sorted.
func (p *Palette) ColorNames() []string {
	names := driver.PaletteRoleNames()
	for n := range p.Colors {
		if !isPaletteRole(n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// SetColor sets the role named name, as Color names it.
func (p *Palette) SetColor(name string, c Color) {
	if ptr := p.rolePtr(name); ptr != nil {
		*ptr = c
		return
	}
	if p.Colors == nil {
		p.Colors = map[string]Color{}
	}
	p.Colors[name] = c
}

// knowsColor reports whether a class may name name: the parsed subtree's theme or the host's tokens define it.
func (t *tailwindTheme) knowsColor(name string) bool {
	return t.palette.hasColor(name) || t.hostColors.has(name)
}

// hasColor reports names defined by this theme in either appearance.
func (t *Theme) hasColor(name string) bool {
	if t == nil {
		return false
	}
	_, light := t.Light.Color(name)
	_, dark := t.Dark.Color(name)
	return light || dark
}

// clone returns p with a Colors of its own.
func (p Palette) clone() Palette {
	p.Colors = maps.Clone(p.Colors)
	return p
}

// Theme is a look in both appearances: a palette for each, the corner
// radius components start from and font families, empty for the
// system's. Scope.SetTheme gives it to a subtree; treat a theme given as
// read-only.
type Theme struct {
	Light, Dark Palette
	Radius      Points
	Sans, Mono  string
	// Tokens are the theme's design tokens that are no colors, by name:
	// lengths ("12px"), numbers ("500", "1.5") and font families, as a
	// shadcn/ui theme file's theme section names them.
	Tokens map[string]string
	// Tailwind is the Tailwind theme the subtree's classes resolve
	// against; nil is Tailwind's default.
	Tailwind *Tailwind
	// Dynamic shows the theme in the system's dynamic colors where the
	// device has them (Env.DynamicColors), following a new wallpaper in
	// place: the accent is the scheme's primary, the page, cards, text
	// and edges its surfaces, texts on them and outlines, and the roles
	// package ui, shadcn/ui's tokens and the system's tab bar and switch
	// name follow them. The semantic colors, radius and fonts stay the
	// theme's, and so do its colors where the device has none.
	Dynamic bool
}

// Clone returns a copy of t that shares nothing with it.
func (t *Theme) Clone() *Theme {
	c := *t
	c.Light, c.Dark = t.Light.clone(), t.Dark.clone()
	c.Tokens = maps.Clone(t.Tokens)
	return &c
}

var defaultThemeTemplate = buildDefaultTheme()

// DefaultTheme returns NSGo's theme, which a tree shows until the app
// sets one: neutral grays with a blue accent. Its Colors hold shadcn/ui's
// tokens, which theme files and classes name, and the roles package ui's
// components read (ui.Colors): insets and tracks recess with the text's
// color, fields take the border, hairlines a fainter text color, light
// is the inverse of the page.
func DefaultTheme() *Theme {
	return defaultThemeTemplate.Clone()
}

func buildDefaultTheme() Theme {
	text, dark := RGB(0x333333), RGB(0xeaeaea)
	t := Theme{
		Light: Palette{
			Background: RGB(0xffffff), Surface: RGB(0xffffff), SurfaceHover: text.Faded(0.08), SurfacePressed: text.Faded(0.14),
			Border: text.Faded(0.16), Text: text, TextMuted: text.Faded(0.55),
			Accent: RGB(0x007aff), AccentHover: RGB(0x006be0), AccentPressed: RGB(0x005cbf), AccentText: RGB(0xffffff),
			Danger: RGB(0xb4444c), Warning: RGB(0xb45309), Success: RGB(0x059669),
			Selection: RGBA(0x007aff, 0.22), Focus: RGBA(0x007aff, 0.55), Scrollbar: text.Faded(0.30),
			Colors: make(map[string]Color, 42),
		},
		Dark: Palette{
			Background: RGB(0x1f1f1f), Surface: RGB(0x292929), SurfaceHover: dark.Faded(0.08), SurfacePressed: dark.Faded(0.14),
			Border: dark.Faded(0.16), Text: dark, TextMuted: dark.Faded(0.55),
			Accent: RGB(0x0a84ff), AccentHover: RGB(0x2793ff), AccentPressed: RGB(0x0974e0), AccentText: RGB(0xffffff),
			Danger: RGB(0xe58f95), Warning: RGB(0xe6b567), Success: RGB(0x79bea1),
			Selection: RGBA(0x0a84ff, 0.24), Focus: RGBA(0x0a84ff, 0.8), Scrollbar: dark.Faded(0.35),
			Colors: make(map[string]Color, 42),
		},
		Radius: 8,
	}
	for name, c := range defaultShadcnLight() {
		if !isPaletteRole(name) {
			t.Light.SetColor(name, c)
		}
	}
	for name, c := range defaultShadcnDark() {
		if !isPaletteRole(name) {
			t.Dark.SetColor(name, c)
		}
	}
	for name, c := range map[string]Color{
		"inset": RGB(0xf1f1f1), "raised": RGB(0xffffff), "field": RGB(0xfdfdfd), "fieldBorder": t.Light.Border,
		"line": text.Faded(0.12), "faint": text.Faded(0.38), "accentFill": RGB(0x007aff),
		"light": RGB(0x333333), "onLight": RGB(0xffffff), "track": text.Faded(0.25), "knob": RGB(0xffffff),
		"code": RGB(0x373737), "info": RGB(0x0891b2), "down": RGB(0xb4444c),
	} {
		t.Light.SetColor(name, c)
	}
	for name, c := range map[string]Color{
		"inset": RGB(0x282828), "raised": RGB(0x333333), "field": RGB(0x242424), "fieldBorder": t.Dark.Border,
		"line": dark.Faded(0.10), "faint": dark.Faded(0.38), "accentFill": RGB(0x0a84ff),
		"light": RGB(0xeaeaea), "onLight": RGB(0x1f1f1f), "track": dark.Faded(0.28), "knob": RGB(0xf5f5f5),
		"code": RGB(0xdddddd), "info": RGB(0x64d2ff), "down": RGB(0xe58f95),
	} {
		t.Dark.SetColor(name, c)
	}
	return t
}

// defaultShadcnLight and defaultShadcnDark are shadcn/ui's neutral tokens, NSH's
// defaults, which a theme file replaces. Those that name a role of the
// palette's (background, border, accent) keep NSGo's.
func defaultShadcnLight() map[string]Color {
	return map[string]Color{
		"foreground": RGB(0x0a0a0a), "card": RGB(0xffffff), "card-foreground": RGB(0x0a0a0a), "popover": RGB(0xffffff),
		"popover-foreground": RGB(0x0a0a0a), "primary": RGB(0x171717), "primary-foreground": RGB(0xfafafa),
		"secondary": RGB(0xf5f5f5), "secondary-foreground": RGB(0x171717), "muted": RGB(0xf5f5f5),
		"muted-foreground": RGB(0x737373), "accent-foreground": RGB(0x171717), "destructive": RGB(0xe7000b),
		"input": RGB(0xe5e5e5), "ring": RGB(0xa1a1a1), "chart-1": RGB(0xf54900), "chart-2": RGB(0x009689),
		"chart-3": RGB(0x104e64), "chart-4": RGB(0xffb900), "chart-5": RGB(0xfe9a00), "sidebar": RGB(0xfafafa),
		"sidebar-foreground": RGB(0x0a0a0a), "sidebar-primary": RGB(0x171717), "sidebar-primary-foreground": RGB(0xfafafa),
		"sidebar-accent": RGB(0xf5f5f5), "sidebar-accent-foreground": RGB(0x171717), "sidebar-border": RGB(0xe5e5e5),
		"sidebar-ring": RGB(0xa1a1a1),
	}
}

func defaultShadcnDark() map[string]Color {
	return map[string]Color{
		"foreground": RGB(0xfafafa), "card": RGB(0x171717), "card-foreground": RGB(0xfafafa), "popover": RGB(0x171717),
		"popover-foreground": RGB(0xfafafa), "primary": RGB(0xe5e5e5), "primary-foreground": RGB(0x171717),
		"secondary": RGB(0x262626), "secondary-foreground": RGB(0xfafafa), "muted": RGB(0x262626),
		"muted-foreground": RGB(0xa1a1a1), "accent-foreground": RGB(0xfafafa), "destructive": RGB(0xff6467),
		"input": RGBA(0xffffff, 0.15), "ring": RGB(0x737373), "chart-1": RGB(0x1447e6), "chart-2": RGB(0x00bc7d),
		"chart-3": RGB(0xfe9a00), "chart-4": RGB(0xad46ff), "chart-5": RGB(0xff2056), "sidebar": RGB(0x171717),
		"sidebar-foreground": RGB(0xfafafa), "sidebar-primary": RGB(0x1447e6), "sidebar-primary-foreground": RGB(0xfafafa),
		"sidebar-accent": RGB(0x262626), "sidebar-accent-foreground": RGB(0xfafafa), "sidebar-border": RGBA(0xffffff, 0.1),
		"sidebar-ring": RGB(0x737373),
	}
}

// ParseTheme reads a theme file over DefaultTheme: radius, sans and
// mono, and light and dark maps of role names, as Palette.Color names
// them, to CSS colors. YAML reads JSON as well.
//
//	radius: 8
//	light:
//	  accent: "#007aff"
//	  inset: "#f1f1f1"
//	dark:
//	  accent: "#0a84ff"
//
// It reads a shadcn/ui theme file too, as NSH's apps name theirs: the
// CSS variables of cssVars' theme, light and dark sections, where a
// value may name another (var(--brand)) and dark's go over light's. A
// variable that is a color is a role of the palettes; the others are
// Tokens, radius and font-sans and font-mono setting Radius, Sans and
// Mono too.
func ParseTheme(data []byte) (*Theme, error) {
	raw, err := parse.YAML(data)
	if err != nil {
		return nil, fmt.Errorf("core: theme: %w", err)
	}
	var root map[string]any
	if raw != nil {
		var ok bool
		if root, ok = raw.(map[string]any); !ok {
			return nil, fmt.Errorf("core: theme: expected a mapping")
		}
	}
	t := DefaultTheme()
	if v, ok := root["radius"]; ok && v != nil {
		r, err := twNumber[Points](v, "radius")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		t.Radius = r
	}
	if v, ok := root["sans"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("core: theme: sans must be a string")
		}
		if s != "" {
			t.Sans = s
		}
	}
	if v, ok := root["mono"]; ok && v != nil {
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("core: theme: mono must be a string")
		}
		if s != "" {
			t.Mono = s
		}
	}
	if rawSyntax := root["syntax"]; rawSyntax != nil {
		group, ok := rawSyntax.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("core: theme: syntax must be a map")
		}
		flat := map[string]string{}
		if err := readSyntaxGroup("syntax", group, flat); err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		if err := t.readVars(flat, nil, nil); err != nil {
			return nil, err
		}
	}
	for _, m := range []struct {
		p    *Palette
		name string
	}{{&t.Light, "light"}, {&t.Dark, "dark"}} {
		if root[m.name] == nil {
			continue
		}
		sec, err := readThemeSection(root[m.name], m.name)
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		for _, name := range slices.Sorted(maps.Keys(sec)) {
			v := sec[name]
			if isSyntaxStyleToken(name) {
				n, ok := evalTokenNumber(v, 16, nil)
				if !ok {
					return nil, fmt.Errorf("core: theme: %s.%s: invalid number %q", m.name, name, v)
				}
				if t.Tokens == nil {
					t.Tokens = map[string]string{}
				}
				t.Tokens[name] = formatTokenNumber(n)
				continue
			}
			c, err := ParseColor(v)
			if err != nil {
				return nil, fmt.Errorf("core: theme: %s.%s: %w", m.name, name, err)
			}
			if c.IsDeferred() {
				return nil, fmt.Errorf("core: theme: %s.%s: palette color %q must be a concrete color", m.name, name, v)
			}
			m.p.SetColor(name, c)
		}
	}
	if cv := root["cssVars"]; cv != nil {
		vars, ok := cv.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("core: theme: cssVars must be a map")
		}
		themeVars, err := readThemeSection(vars["theme"], "cssVars.theme")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		lightVars, err := readThemeSection(vars["light"], "cssVars.light")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		darkVars, err := readThemeSection(vars["dark"], "cssVars.dark")
		if err != nil {
			return nil, fmt.Errorf("core: theme: %w", err)
		}
		if len(themeVars)+len(lightVars)+len(darkVars) > 0 {
			if err := t.readVars(themeVars, lightVars, darkVars); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
}

// isFontFamilyToken reports whether a theme token name is a font family rather
// than a font weight: Tailwind 4 splits --font-* (families) and --font-weight-* (numbers).
func isFontFamilyToken(name string) bool {
	return strings.HasPrefix(name, "font-") && !strings.HasPrefix(name, "font-weight-")
}

// isSyntaxKey reports whether key is one of GPUI Kit / NSH's syntax highlight keys.
func isSyntaxKey(key string) bool {
	switch key {
	case "comment", "keyword", "string", "number", "title", "attribute", "type", "operator":
		return true
	}
	return false
}

func isSyntaxColorToken(name string) bool {
	k, ok := strings.CutPrefix(name, "syntax-")
	return ok && isSyntaxKey(k)
}

func isSyntaxStyleToken(name string) bool {
	rest, ok := strings.CutPrefix(name, "syntax-")
	if !ok {
		return false
	}
	if k, ok := strings.CutSuffix(rest, "-italic"); ok {
		return isSyntaxKey(k)
	}
	if k, ok := strings.CutSuffix(rest, "-font-weight"); ok {
		return isSyntaxKey(k)
	}
	return false
}

// readThemeSection reads a theme or cssVars section map, flattening an optional
// syntax group into syntax-<key>, syntax-<key>-italic and syntax-<key>-font-weight tokens.
func readThemeSection(v any, section string) (map[string]string, error) {
	if v == nil {
		return nil, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s must be a map", section)
	}
	out := make(map[string]string, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		val := m[k]
		if k == "syntax" {
			if val == nil {
				continue
			}
			group, ok := val.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s.syntax must be a map", section)
			}
			if err := readSyntaxGroup(section+".syntax", group, out); err != nil {
				return nil, err
			}
			continue
		}
		if val == nil {
			out[k] = ""
			continue
		}
		switch s := val.(type) {
		case string:
			out[k] = s
		case int, float64, bool:
			out[k] = fmt.Sprint(s)
		default:
			return nil, fmt.Errorf("%s.%s must be a string", section, k)
		}
	}
	return out, nil
}

// readSyntaxGroup flattens a theme's syntax group into flat CSS token entries.
func readSyntaxGroup(at string, group map[string]any, out map[string]string) error {
	for _, key := range slices.Sorted(maps.Keys(group)) {
		if !isSyntaxKey(key) {
			return fmt.Errorf("%s.%s: unknown syntax key", at, key)
		}
		raw := group[key]
		if raw == nil {
			continue
		}
		fields, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("%s.%s must be a map", at, key)
		}
		for _, field := range slices.Sorted(maps.Keys(fields)) {
			fv := fields[field]
			if fv == nil {
				continue
			}
			switch field {
			case "color":
				s, ok := fv.(string)
				if !ok {
					return fmt.Errorf("%s.%s.color must be a string", at, key)
				}
				out["syntax-"+key] = s
			case "font_style":
				s, ok := fv.(string)
				if !ok || (s != "italic" && s != "normal") {
					return fmt.Errorf("%s.%s.font_style must be \"italic\" or \"normal\"", at, key)
				}
				if s == "italic" {
					out["syntax-"+key+"-italic"] = "1"
				} else {
					out["syntax-"+key+"-italic"] = "0"
				}
			case "font_weight":
				switch w := fv.(type) {
				case int:
					if w < 1 || w > 1000 {
						return fmt.Errorf("%s.%s.font_weight out of range: %d", at, key, w)
					}
					out["syntax-"+key+"-font-weight"] = strconv.Itoa(w)
				case float64:
					if math.IsNaN(w) || math.IsInf(w, 0) || w < 1 || w > 1000 {
						return fmt.Errorf("%s.%s.font_weight out of range: %v", at, key, w)
					}
					out["syntax-"+key+"-font-weight"] = strconv.FormatFloat(w, 'f', -1, 64)
				case string:
					out["syntax-"+key+"-font-weight"] = w
				default:
					return fmt.Errorf("%s.%s.font_weight must be a number", at, key)
				}
			default:
				return fmt.Errorf("%s.%s.%s: unknown syntax field", at, key, field)
			}
		}
	}
	return nil
}

// readVars sets t from a shadcn/ui theme's CSS variables.
func (t *Theme) readVars(theme, light, dark map[string]string) error {
	lightVars := maps.Clone(theme)
	if lightVars == nil {
		lightVars = map[string]string{}
	}
	maps.Copy(lightVars, light)
	darkVars := maps.Clone(lightVars)
	maps.Copy(darkVars, dark)
	baseLookup := func(vars map[string]string) func(string) (string, bool) {
		return func(name string) (string, bool) {
			if v, ok := vars[name]; ok {
				return v, true
			}
			if t.Tokens != nil {
				if v, ok := t.Tokens[name]; ok {
					return v, true
				}
			}
			if name == "radius" {
				return formatTokenNumber(tokenNumber{value: float32(t.Radius), kind: tokenNumberLength}), true
			}
			return "", false
		}
	}
	for _, a := range []struct {
		p    *Palette
		vars map[string]string
	}{{&t.Light, lightVars}, {&t.Dark, darkVars}} {
		lookup := baseLookup(a.vars)
		for _, name := range slices.Sorted(maps.Keys(a.vars)) {
			raw := a.vars[name]
			if isFontFamilyToken(name) {
				v, err := resolveVar(a.vars, name, 0)
				if err != nil {
					return fmt.Errorf("core: theme: --%s: %w", name, err)
				}
				if t.Tokens == nil {
					t.Tokens = map[string]string{}
				}
				t.Tokens[name] = v
				continue
			}
			if isSyntaxStyleToken(name) || strings.HasPrefix(name, "font-weight-") {
				n, ok := evalTokenNumber(raw, 16, lookup)
				if !ok {
					return fmt.Errorf("core: theme: --%s: invalid number %q", name, raw)
				}
				if t.Tokens == nil {
					t.Tokens = map[string]string{}
				}
				t.Tokens[name] = formatTokenNumber(n)
				continue
			}
			if n, ok := evalTokenNumber(raw, 16, lookup); ok {
				if isSyntaxColorToken(name) {
					return fmt.Errorf("core: theme: --%s: expected a CSS color, got %q", name, raw)
				}
				if t.Tokens == nil {
					t.Tokens = map[string]string{}
				}
				t.Tokens[name] = formatTokenNumber(n)
				continue
			}
			if isNumberExpr(raw) {
				return fmt.Errorf("core: theme: --%s: invalid number expression %q", name, raw)
			}
			v, err := resolveVar(a.vars, name, 0)
			if err != nil {
				return fmt.Errorf("core: theme: --%s: %w", name, err)
			}
			if c, err := ParseColor(v); err == nil && !c.IsDeferred() {
				a.p.SetColor(name, c)
				continue
			}
			if isSyntaxColorToken(name) {
				return fmt.Errorf("core: theme: --%s: invalid color %q", name, v)
			}
			if t.Tokens == nil {
				t.Tokens = map[string]string{}
			}
			t.Tokens[name] = v
		}
	}
	if r, ok := t.Tokens["radius"]; ok {
		if n, ok := evalTokenNumber(r, 16, t.tokenLookup(nil)); ok && n.value >= 0 {
			t.Radius = Points(n.value)
		}
	}
	if s, ok := t.Tokens["font-sans"]; ok {
		t.Sans = s
	}
	if m, ok := t.Tokens["font-mono"]; ok {
		t.Mono = m
	}
	return nil
}

// tokenNumberKind distinguishes CSS lengths ("20px", "1.25rem") from unitless
// numbers ("1.4286", "500") so text-<step>--line-height can apply exact points
// or a font-size multiple; mixed expressions (like calc(4px + 1)) stay lengths.
type tokenNumberKind uint8

const (
	tokenNumberUnitless tokenNumberKind = iota
	tokenNumberLength
	tokenNumberMixed
)

type tokenNumber struct {
	value float32
	kind  tokenNumberKind
}

func (n tokenNumber) isUnitless() bool { return n.kind == tokenNumberUnitless }

func (a tokenNumberKind) same(b tokenNumberKind) tokenNumberKind {
	if a == b && (a == tokenNumberLength || a == tokenNumberUnitless) {
		return a
	}
	return tokenNumberMixed
}

func (a tokenNumberKind) mulDiv(b tokenNumberKind, div bool) tokenNumberKind {
	if !div {
		switch {
		case a == tokenNumberUnitless && b == tokenNumberUnitless:
			return tokenNumberUnitless
		case (a == tokenNumberLength && b == tokenNumberUnitless) || (a == tokenNumberUnitless && b == tokenNumberLength):
			return tokenNumberLength
		default:
			return tokenNumberMixed
		}
	}
	switch {
	case a == tokenNumberUnitless && b == tokenNumberUnitless:
		return tokenNumberUnitless
	case a == tokenNumberLength && b == tokenNumberUnitless:
		return tokenNumberLength
	case a == tokenNumberLength && b == tokenNumberLength:
		return tokenNumberUnitless
	default:
		return tokenNumberMixed
	}
}

func formatTokenNumber(n tokenNumber) string {
	s := strconv.FormatFloat(float64(n.value), 'f', -1, 32)
	if s == "-0" {
		s = "0"
	}
	if n.isUnitless() {
		return s
	}
	return s + "px"
}

func isNumberExpr(s string) bool {
	s = strings.TrimSpace(s)
	for _, prefix := range []string{"calc(", "min(", "max(", "clamp("} {
		if len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

const maxTokenExprDepth = 16

// evalTokenNumber evaluates a CSS number or length token: literals (px, rem,
// pt or unitless), var(--name[, fallback]), calc(), min(), max() and clamp().
func evalTokenNumber(input string, rem Points, lookup func(name string) (string, bool)) (tokenNumber, bool) {
	if rem <= 0 {
		rem = 16
	}
	p := tokenNumberParser{
		input:  input,
		rem:    rem,
		lookup: lookup,
	}
	return p.parseValue()
}

type tokenNumberParser struct {
	input  string
	pos    int
	rem    Points
	lookup func(name string) (string, bool)
	seen   map[string]bool
	depth  int
}

func (p *tokenNumberParser) skipWS() {
	for p.pos < len(p.input) && isCSSSpace(p.input[p.pos]) {
		p.pos++
	}
}

func (p *tokenNumberParser) hasPrefixCI(prefix string) bool {
	return len(p.input)-p.pos >= len(prefix) && strings.EqualFold(p.input[p.pos:p.pos+len(prefix)], prefix)
}

func (p *tokenNumberParser) parseValue() (tokenNumber, bool) {
	p.skipWS()
	var n tokenNumber
	var ok bool
	switch {
	case p.hasPrefixCI("calc("):
		n, ok = p.parseGroup(len("calc("))
	case p.hasPrefixCI("min("):
		n, ok = p.parseComparison("min", len("min("))
	case p.hasPrefixCI("max("):
		n, ok = p.parseComparison("max", len("max("))
	case p.hasPrefixCI("clamp("):
		n, ok = p.parseComparison("clamp", len("clamp("))
	case p.hasPrefixCI("var("):
		n, ok = p.parseVar()
	default:
		n, ok = p.parseSignedLiteral()
	}
	if !ok {
		return tokenNumber{}, false
	}
	p.skipWS()
	return n, p.pos == len(p.input)
}

func (p *tokenNumberParser) parseGroup(openLen int) (tokenNumber, bool) {
	if p.depth >= maxTokenExprDepth {
		return tokenNumber{}, false
	}
	p.pos += openLen
	p.depth++
	n, ok := p.parseAddSub()
	p.depth--
	if !ok {
		return tokenNumber{}, false
	}
	p.skipWS()
	if p.pos >= len(p.input) || p.input[p.pos] != ')' {
		return tokenNumber{}, false
	}
	p.pos++
	return n, true
}

func (p *tokenNumberParser) parseAddSub() (tokenNumber, bool) {
	acc, ok := p.parseMulDiv()
	if !ok {
		return tokenNumber{}, false
	}
	for {
		beforeWS := p.pos
		p.skipWS()
		if p.pos >= len(p.input) || (p.input[p.pos] != '+' && p.input[p.pos] != '-') {
			p.pos = beforeWS
			break
		}
		// CSS calc() requires whitespace on both sides of binary + and -.
		if p.pos == beforeWS {
			return tokenNumber{}, false
		}
		op := p.input[p.pos]
		p.pos++
		afterOp := p.pos
		p.skipWS()
		if p.pos == afterOp {
			return tokenNumber{}, false
		}
		rhs, ok := p.parseMulDiv()
		if !ok {
			return tokenNumber{}, false
		}
		var next float64
		if op == '+' {
			next = float64(acc.value) + float64(rhs.value)
		} else {
			next = float64(acc.value) - float64(rhs.value)
		}
		if math.IsNaN(next) || math.IsInf(next, 0) {
			return tokenNumber{}, false
		}
		acc = tokenNumber{value: float32(next), kind: acc.kind.same(rhs.kind)}
	}
	return acc, true
}

func (p *tokenNumberParser) parseMulDiv() (tokenNumber, bool) {
	acc, ok := p.parsePrimary()
	if !ok {
		return tokenNumber{}, false
	}
	for {
		saved := p.pos
		p.skipWS()
		if p.pos >= len(p.input) || (p.input[p.pos] != '*' && p.input[p.pos] != '/') {
			p.pos = saved
			break
		}
		op := p.input[p.pos]
		p.pos++
		rhs, ok := p.parsePrimary()
		if !ok {
			return tokenNumber{}, false
		}
		if op == '/' && rhs.value == 0 {
			return tokenNumber{}, false
		}
		var next float64
		if op == '*' {
			next = float64(acc.value) * float64(rhs.value)
		} else {
			next = float64(acc.value) / float64(rhs.value)
		}
		if math.IsNaN(next) || math.IsInf(next, 0) {
			return tokenNumber{}, false
		}
		acc = tokenNumber{value: float32(next), kind: acc.kind.mulDiv(rhs.kind, op == '/')}
	}
	return acc, true
}

func (p *tokenNumberParser) parsePrimary() (tokenNumber, bool) {
	p.skipWS()
	switch {
	case p.hasPrefixCI("calc("):
		return p.parseGroup(len("calc("))
	case p.hasPrefixCI("min("):
		return p.parseComparison("min", len("min("))
	case p.hasPrefixCI("max("):
		return p.parseComparison("max", len("max("))
	case p.hasPrefixCI("clamp("):
		return p.parseComparison("clamp", len("clamp("))
	case p.hasPrefixCI("var("):
		return p.parseVar()
	case p.pos < len(p.input) && p.input[p.pos] == '(':
		return p.parseGroup(1)
	default:
		return p.parseSignedLiteral()
	}
}

func (p *tokenNumberParser) parseComparison(fn string, openLen int) (tokenNumber, bool) {
	if p.depth >= maxTokenExprDepth {
		return tokenNumber{}, false
	}
	p.pos += openLen
	p.depth++
	var args []tokenNumber
	ok := false
	for {
		arg, argOK := p.parseAddSub()
		if !argOK {
			break
		}
		args = append(args, arg)
		p.skipWS()
		if p.pos >= len(p.input) {
			break
		}
		if p.input[p.pos] == ',' {
			p.pos++
			continue
		}
		if p.input[p.pos] == ')' {
			p.pos++
			ok = true
			break
		}
		break
	}
	p.depth--
	if !ok || len(args) == 0 {
		return tokenNumber{}, false
	}
	kind := args[0].kind
	for _, a := range args[1:] {
		kind = kind.same(a.kind)
	}
	switch fn {
	case "min":
		v := args[0].value
		for _, a := range args[1:] {
			v = min(v, a.value)
		}
		return tokenNumber{value: v, kind: kind}, true
	case "max":
		v := args[0].value
		for _, a := range args[1:] {
			v = max(v, a.value)
		}
		return tokenNumber{value: v, kind: kind}, true
	case "clamp":
		if len(args) != 3 {
			return tokenNumber{}, false
		}
		// CSS: the minimum wins when the bounds cross.
		v := max(args[0].value, min(args[1].value, args[2].value))
		return tokenNumber{value: v, kind: kind}, true
	}
	return tokenNumber{}, false
}

func (p *tokenNumberParser) parseVar() (tokenNumber, bool) {
	if p.depth >= maxTokenExprDepth {
		return tokenNumber{}, false
	}
	start := p.pos + len("var(")
	for start < len(p.input) && isCSSSpace(p.input[start]) {
		start++
	}
	if !strings.HasPrefix(p.input[start:], "--") {
		return tokenNumber{}, false
	}
	end, name, fallback, ok := varCallAt(p.input, start+2)
	if !ok {
		return tokenNumber{}, false
	}
	p.pos = end
	if isFontFamilyToken(name) {
		return tokenNumber{}, false
	}
	if p.lookup != nil {
		if raw, found := p.lookup(name); found {
			if p.seen[name] {
				return tokenNumber{}, false
			}
			if p.seen == nil {
				p.seen = map[string]bool{}
			}
			p.seen[name] = true
			sub := tokenNumberParser{
				input:  raw,
				rem:    p.rem,
				lookup: p.lookup,
				seen:   p.seen,
				depth:  p.depth + 1,
			}
			n, ok := sub.parseValue()
			delete(p.seen, name)
			return n, ok
		}
	}
	if fallback == "" {
		return tokenNumber{}, false
	}
	sub := tokenNumberParser{
		input:  fallback,
		rem:    p.rem,
		lookup: p.lookup,
		seen:   p.seen,
		depth:  p.depth + 1,
	}
	return sub.parseValue()
}

func (p *tokenNumberParser) parseSignedLiteral() (tokenNumber, bool) {
	p.skipWS()
	start := p.pos
	if p.pos < len(p.input) && (p.input[p.pos] == '+' || p.input[p.pos] == '-') {
		p.pos++
	}
	digitsStart := p.pos
	hasDigits := false
	for p.pos < len(p.input) && '0' <= p.input[p.pos] && p.input[p.pos] <= '9' {
		p.pos++
		hasDigits = true
	}
	if p.pos < len(p.input) && p.input[p.pos] == '.' {
		dot := p.pos
		p.pos++
		frac := false
		for p.pos < len(p.input) && '0' <= p.input[p.pos] && p.input[p.pos] <= '9' {
			p.pos++
			frac = true
		}
		if !frac {
			p.pos = dot
		} else {
			hasDigits = true
		}
	}
	if !hasDigits || p.pos == digitsStart {
		return tokenNumber{}, false
	}
	if p.pos < len(p.input) && (p.input[p.pos] == 'e' || p.input[p.pos] == 'E') {
		expPos := p.pos
		p.pos++
		if p.pos < len(p.input) && (p.input[p.pos] == '+' || p.input[p.pos] == '-') {
			p.pos++
		}
		expDigits := false
		for p.pos < len(p.input) && '0' <= p.input[p.pos] && p.input[p.pos] <= '9' {
			p.pos++
			expDigits = true
		}
		if !expDigits {
			p.pos = expPos
		}
	}
	f, err := strconv.ParseFloat(p.input[start:p.pos], 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return tokenNumber{}, false
	}
	unitStart := p.pos
	for p.pos < len(p.input) && (isWordByte(p.input[p.pos]) || p.input[p.pos] == '%') {
		p.pos++
	}
	unit := p.input[unitStart:p.pos]
	switch strings.ToLower(unit) {
	case "":
		return tokenNumber{value: float32(f), kind: tokenNumberUnitless}, true
	case "px":
		return tokenNumber{value: float32(f), kind: tokenNumberLength}, true
	case "rem":
		return tokenNumber{value: float32(f * float64(p.rem)), kind: tokenNumberLength}, true
	case "pt":
		return tokenNumber{value: float32(f * (4.0 / 3.0)), kind: tokenNumberLength}, true
	default:
		return tokenNumber{}, false
	}
}

// tokenLookup looks up a non-color token by name in host over t, falling back to
// t.Radius for "radius".
func (t *Theme) tokenLookup(host map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if host != nil {
			if v, ok := host[name]; ok {
				return v, true
			}
		}
		if t != nil {
			if v, ok := t.Tokens[name]; ok {
				return v, true
			}
			if name == "radius" {
				return formatTokenNumber(tokenNumber{value: float32(t.Radius), kind: tokenNumberLength}), true
			}
		}
		return "", false
	}
}

// replaceVarRefs returns v with each var(--name) and var(--name,
// fallback) in it replaced by what fn returns for it. It is scanned by
// hand rather than with a regular expression, so apps link none for it.
func replaceVarRefs(v string, fn func(name, fallback string) string) string {
	var b strings.Builder
	last := 0
	for i := 0; ; {
		at := strings.Index(v[i:], "var(--")
		if at < 0 {
			break
		}
		start := i + at
		end, name, fallback, ok := varRefAt(v, start+len("var(--"))
		if !ok {
			i = start + 1
			continue
		}
		b.WriteString(v[last:start])
		b.WriteString(fn(name, fallback))
		last, i = end, end
	}
	if last == 0 {
		return v
	}
	b.WriteString(v[last:])
	return b.String()
}

// varRefAt reads the rest of a var( from v[i:], just past its "--": the
// name, then ")" or, after a comma and spaces, the fallback up to it.
func varRefAt(v string, i int) (end int, name, fallback string, ok bool) {
	j := i
	for j < len(v) && (isWordByte(v[j]) || v[j] == '-') {
		j++
	}
	if j == i {
		return 0, "", "", false
	}
	name = v[i:j]
	if j < len(v) && v[j] == ')' {
		return j + 1, name, "", true
	}
	k := j
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	if k == len(v) || v[k] != ',' {
		return 0, "", "", false
	}
	k++
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	close := strings.IndexAny(v[k:], "()")
	if close < 0 || v[k+close] != ')' {
		return 0, "", "", false
	}
	return k + close + 1, name, v[k : k+close], true
}

// varCallAt is varRefAt allowing balanced parentheses in the fallback
// (such as var(--missing, calc(4px + 2px))), used by tokenNumberParser.
func varCallAt(v string, i int) (end int, name, fallback string, ok bool) {
	j := i
	for j < len(v) && (isWordByte(v[j]) || v[j] == '-') {
		j++
	}
	if j == i {
		return 0, "", "", false
	}
	name = v[i:j]
	if j < len(v) && v[j] == ')' {
		return j + 1, name, "", true
	}
	k := j
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	if k == len(v) || v[k] != ',' {
		return 0, "", "", false
	}
	k++
	for k < len(v) && isCSSSpace(v[k]) {
		k++
	}
	depth := 0
	for end := k; end < len(v); end++ {
		switch v[end] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return end + 1, name, strings.TrimSpace(v[k:end]), true
			}
			depth--
		}
	}
	return 0, "", "", false
}

// isWordByte reports whether c is a letter, a digit or an underscore.
func isWordByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_'
}

// isCSSSpace reports whether c is a space as \s matches one.
func isCSSSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// resolveVar is variable name's value with the variables it names
// replaced by theirs.
func resolveVar(vars map[string]string, name string, depth int) (string, error) {
	if depth > 16 {
		return "", fmt.Errorf("variables name each other")
	}
	v, ok := vars[name]
	if !ok {
		return "", fmt.Errorf("no variable --%s", name)
	}
	var err error
	out := replaceVarRefs(v, func(name, fallback string) string {
		r, e := resolveVar(vars, name, depth+1)
		if e != nil {
			if fallback != "" {
				return fallback
			}
			err = e
		}
		return r
	})
	return out, err
}

// scopeTheme and scopeAppearance key the scope values SetTheme and
// SetSubtreeAppearance keep.
type (
	scopeTheme      struct{}
	scopeAppearance struct{}
)

// SetTheme gives cx and everything it builds from now on theme t; a nil t takes back what an earlier call gave, so the theme above shows. Called at the app's root it is the app's theme; a deeper call wins for its subtree, so a sidebar or a panel can take another. A theme changed after it is set is not followed: set a changed copy instead.
func (cx *Scope) SetTheme(t *Theme) {
	o := cx
	if s, ok := o.values[scopeTheme{}].(*Signal[*Theme]); ok {
		s.Set(t)
		return
	}
	if o.values == nil {
		o.values = map[any]any{}
	}
	o.values[scopeTheme{}] = NewSignal(o, t)
	if o.parent != nil {
		o.rt.subtreeTheme = true
	}
	if fn := o.rt.onPaletteScope; fn != nil {
		fn(o)
	}
}

// SetSubtreeAppearance shows cx and everything it builds from now on
// light or dark whatever the appearance above it, the platform's views
// in it too where the platform scopes appearance to a view;
// AppearanceSystem follows the one above again. Scope.SetAppearance
// forces the app's.
func (cx *Scope) SetSubtreeAppearance(a Appearance) {
	o := cx
	if s, ok := o.values[scopeAppearance{}].(*Signal[Appearance]); ok {
		s.Set(a)
		return
	}
	if o.values == nil {
		o.values = map[any]any{}
	}
	o.values[scopeAppearance{}] = NewSignal(o, a)
	o.rt.subtreeAppearance = true
	if fn := o.rt.onPaletteScope; fn != nil {
		fn(o)
	}
}

// subtreeOwner is the scope Theme, Dark and Palette resolve cx's subtree from:
// the running owner when it is cx or inside cx's subtree, else cx itself. Code
// running under an owner outside cx, such as the app scope over a window's,
// reads cx's own subtree rather than that owner's overrides.
func (cx *Scope) subtreeOwner() *Scope {
	o := cx.current()
	if o == cx {
		return cx
	}
	for s := o; s != nil; s = s.parent {
		if s == cx {
			return o
		}
	}
	return cx
}

// Theme returns the theme of cx's subtree: the nearest SetTheme's, else
// DefaultTheme (adopting Env.AccentColor when the platform reports one), with
// any host non-color tokens overlaid. Host color tokens reach its colors
// through Palette. The running owner is followed only when it is cx or in cx's
// subtree; an owner outside cx reads cx's own subtree. A binding that reads it
// runs again when it changes.
func (cx *Scope) Theme() *Theme {
	var base *Theme
	for s := cx.subtreeOwner(); s != nil; s = s.parent {
		if sig, ok := s.values[scopeTheme{}].(*Signal[*Theme]); ok {
			if t := sig.Get(); t != nil {
				base = cx.dynamicTheme(t)
				break
			}
		}
	}
	if base == nil {
		base = cx.systemDefaultTheme()
	}
	return cx.hostTheme(base)
}

// hostTheme overlays the embedding host's non-color tokens onto t, cached per
// host token set so repeated reads share one *Theme pointer.
func (cx *Scope) hostTheme(t *Theme) *Theme {
	tok := cx.Env().tokens.Get()
	if len(tok.tokens) == 0 {
		return t
	}
	rt := cx.rt
	if rt.hostThemeID != tok.id || len(rt.hostThemes) >= 16 {
		rt.hostThemeID, rt.hostThemes = tok.id, nil
	}
	if h := rt.hostThemes[t]; h != nil {
		return h
	}
	h := t.Clone()
	if h.Tokens == nil {
		h.Tokens = make(map[string]string, len(tok.tokens))
	}
	maps.Copy(h.Tokens, tok.tokens)
	if r, ok := h.Tokens["radius"]; ok {
		if n, ok := evalTokenNumber(r, 16, h.tokenLookup(nil)); ok && n.value >= 0 {
			h.Radius = Points(n.value)
		}
	}
	if s, ok := h.Tokens["font-sans"]; ok {
		h.Sans = s
	}
	if m, ok := h.Tokens["font-mono"]; ok {
		h.Mono = m
	}
	if rt.hostThemes == nil {
		rt.hostThemes = map[*Theme]*Theme{}
	}
	rt.hostThemes[t] = h
	return h
}

// systemDefaultTheme returns DefaultTheme, with its accent family derived from
// the environment's system accent color when the platform reports one. Reading
// Env.AccentColor tracks live system accent changes.
func (cx *Scope) systemDefaultTheme() *Theme {
	accent := cx.Env().AccentColor()
	if accent == 0 {
		return cx.rt.defaultTheme()
	}
	rt := cx.rt
	if rt.accentTheme != nil && rt.accentColor == accent {
		return rt.accentTheme
	}
	t := rt.defaultTheme().withSystemAccent(accent)
	rt.accentColor, rt.accentTheme = accent, t
	return t
}

// dynamicTheme is t in the system's dynamic colors if it asks for them
// (Theme.Dynamic) and the device has them, made once for each scheme.
func (cx *Scope) dynamicTheme(t *Theme) *Theme {
	if !t.Dynamic {
		return t
	}
	colors, ok := cx.Env().DynamicColors()
	if !ok {
		return t
	}
	rt := cx.rt
	// A new scheme, or more themes than an app sets, starts again.
	if rt.dynamicColors != colors || len(rt.dynamicThemes) >= 16 {
		rt.dynamicColors, rt.dynamicThemes = colors, nil
	}
	if d := rt.dynamicThemes[t]; d != nil {
		return d
	}
	d := t.withDynamicColors(colors)
	if rt.dynamicThemes == nil {
		rt.dynamicThemes = map[*Theme]*Theme{}
	}
	rt.dynamicThemes[t] = d
	return d
}

// Dark reports whether cx's subtree shows dark: as the nearest
// SetSubtreeAppearance forces it, else as the app shows (Env.Dark).
func (cx *Scope) Dark() bool {
	switch subtreeAppearance(cx.subtreeOwner()) {
	case AppearanceLight:
		return false
	case AppearanceDark:
		return true
	}
	return cx.Env().Dark()
}

// subtreeAppearance is the appearance the nearest SetSubtreeAppearance
// above o forces, tracked, or AppearanceSystem.
func subtreeAppearance(o *Scope) Appearance {
	if !o.rt.subtreeAppearance {
		return AppearanceSystem
	}
	for s := o; s != nil; s = s.parent {
		if sig, ok := s.values[scopeAppearance{}].(*Signal[Appearance]); ok {
			if a := sig.Get(); a != AppearanceSystem {
				return a
			}
		}
	}
	return AppearanceSystem
}

// Palette returns the colors of cx's subtree: its theme's palette in the
// appearance it shows, with the host's tokens over it. A binding that
// reads it runs again when any of them changes.
func (cx *Scope) Palette() Palette {
	return *cx.palettePtr()
}

// ResolveColor returns the concrete 32-bit RGBA color c resolves to in cx's
// subtree. Literal colors are returned unchanged; semantic theme colors and
// currentColor expressions subscribe to cx's palette and resolve against its
// Text color and Palette.
func (cx *Scope) ResolveColor(c Color) Color {
	if !c.IsDeferred() {
		return c
	}
	p := cx.palettePtr()
	return driver.ResolveColor(c, p.Text, p.lookup())
}

func (cx *Scope) palettePtr() *Palette {
	t, dark := cx.Theme(), cx.Dark()
	p := &t.Light
	if dark {
		p = &t.Dark
	}
	if tok := cx.Env().tokens.Get(); tok.any() {
		cp := p.clone()
		tok.apply(&cp, dark)
		return &cp
	}
	return p
}

// paletteUntracked returns cx's active Palette and default text color without
// recording reactive dependencies on cx.
func (cx *Scope) paletteUntracked() (*Palette, Color) {
	var text Color
	p := Untracked(cx, func() *Palette {
		p := cx.palettePtr()
		text = p.Text
		if text == 0 {
			dp := &cx.rt.defaultTheme().Light
			if cx.Dark() {
				dp = &cx.rt.defaultTheme().Dark
			}
			text = dp.Text
		}
		return p
	})
	return p, text
}

// paletteScope returns the nearest scope owning a theme or subtree appearance override for owner within t, or t.root when none does.
func (t *Tree) paletteScope(owner *Scope) *Scope {
	if !t.rt.subtreeTheme && !t.rt.subtreeAppearance {
		return t.root
	}
	for s := owner; s != nil && s != t.root; s = s.parent {
		if s.values != nil {
			if _, ok := s.values[scopeTheme{}]; ok {
				return s
			}
			if _, ok := s.values[scopeAppearance{}]; ok {
				return s
			}
		}
	}
	return t.root
}

// textColorBinding shares one palette subscription among a palette scope's views.
// Views inheriting default text ink subscribe in nodes (only at the start of a
// palette scope; descendants inherit during resolve), while views referencing
// semantic palette roles subscribe in paletteNodes so theme and appearance
// changes re-style them without per-node StyleFunc closures.
type textColorBinding struct {
	color        Color
	palette      *Palette
	rebind       *Signal[uint64]
	nodes        map[*node]struct{}
	paletteNodes map[*node]struct{}
}

func (rt *runtime) defaultTheme() *Theme {
	if rt.theme == nil {
		rt.theme = DefaultTheme()
	}
	return rt.theme
}

// hostColors are a host's Tokens read as colors and non-color tokens. id tells
// one set from another, for the classes parsed with it; the zero set has id 0.
type hostColors struct {
	id           uint64
	values, dark map[string]Color
	tokens       map[string]string
}

func (h hostColors) any() bool { return len(h.values) > 0 || len(h.dark) > 0 || len(h.tokens) > 0 }

// has reports whether the tokens name a color in either appearance.
func (h hostColors) has(name string) bool {
	_, light := h.values[name]
	_, dark := h.dark[name]
	return light || dark
}

func (h hostColors) apply(p *Palette, dark bool) {
	for name, c := range h.values {
		p.SetColor(name, c)
	}
	if dark {
		for name, c := range h.dark {
			p.SetColor(name, c)
		}
	}
}

// parseTokens reads t's colors and non-color tokens (lengths, numbers and font
// families); unreadable values are dropped.
func parseTokens(t Tokens) hostColors {
	var values, dark map[string]Color
	var tokens map[string]string
	combined := maps.Clone(t.Values)
	if combined == nil {
		combined = map[string]string{}
	}
	maps.Copy(combined, t.Dark)
	lookup := func(name string) (string, bool) {
		v, ok := combined[name]
		return v, ok
	}
	readColors := func(m map[string]string, dst *map[string]Color) {
		for name, v := range m {
			if isFontFamilyToken(name) {
				if tokens == nil {
					tokens = map[string]string{}
				}
				tokens[name] = v
				continue
			}
			if c, err := ParseColor(v); err == nil && !c.IsDeferred() {
				if *dst == nil {
					*dst = map[string]Color{}
				}
				(*dst)[name] = c
				continue
			}
			if n, ok := evalTokenNumber(v, 16, lookup); ok {
				if tokens == nil {
					tokens = map[string]string{}
				}
				tokens[name] = formatTokenNumber(n)
				continue
			}
			// Keep calc()/min()/max()/clamp()/var() expressions that may reference
			// a token defined by the app's own theme.
			if isNumberExpr(v) || strings.HasPrefix(strings.TrimSpace(v), "var(") {
				if tokens == nil {
					tokens = map[string]string{}
				}
				tokens[name] = v
			}
		}
	}
	readColors(t.Values, &values)
	readColors(t.Dark, &dark)
	return hostColors{values: values, dark: dark, tokens: tokens}
}
