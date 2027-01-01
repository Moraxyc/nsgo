package ui

import (
	"bytes"
	"fmt"
	"log"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestAvatar shows initials until the photo loads, and its status dot.
func TestAvatar(t *testing.T) {
	each(t, func(t *testing.T, e core.Environment) {
		app, _ := start(t, e, func(cx *core.Scope) core.Node {
			return core.View{Style: core.Style{Direction: core.Row, Gap: 8}, Children: []core.Node{
				Avatar{Name: "ada lovelace", TestID: "plain", Status: AvatarOnline, Label: "Ada Lovelace, online"},
				Avatar{Name: "Grace Hopper", Image: core.Src("https://example.com/grace.png"), TestID: "photo"},
			}}
		})
		plain := app.Find("role:image Ada Lovelace, online")
		if got, want := plain.Frame.Size.Width, avatarSize(0); got != want {
			t.Fatalf("avatar = %v wide, want %v", got, want)
		}
		if len(plain.Children) != 2 {
			t.Fatalf("avatar holds %d views, want the initials and the dot", len(plain.Children))
		}
		app.Find("text:AL")
		app.Find("text:GH")
		app.Load(viewOf(app.Find("photo").Children[1]), core.Size{Width: 96, Height: 96})
		if app.Exists("text:GH") {
			t.Fatal("the initials show over the loaded photo")
		}
	})
}

// viewOf is a selector of v.
func viewOf(v *nsgotest.View) string { return "view:" + strconv.Itoa(int(v.ID)) }

// TestAvatarReactiveBindings updates NameFunc, ImageFunc and StatusFunc in
// place without remounting the avatar's root view.
func TestAvatarReactiveBindings(t *testing.T) {
	var name *core.Signal[string]
	var img *core.Signal[core.ImageSource]
	var status *core.Signal[AvatarStatus]

	app, p := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		name = core.NewSignal(cx, "Ada Lovelace")
		img = core.NewSignalFunc(cx, core.ImageSource{}, nil)
		status = core.NewSignal(cx, AvatarNoStatus)
		return Avatar{
			TestID:     "reactive-avatar",
			NameFunc:   name.Get,
			ImageFunc:  img.Get,
			StatusFunc: status.Get,
		}
	})

	root := app.Find("id:reactive-avatar")
	rootID := root.ID
	app.Find("role:image Ada Lovelace")
	app.Find("text:AL")
	if len(root.Children) != 1 && !root.Children[len(root.Children)-1].Style.Hidden {
		t.Fatalf("AvatarNoStatus should hide status dot, children=%d", len(root.Children))
	}

	// Update name and status in place: same root view ID, updated initials, label, and dot.
	app.Post(func() {
		name.Set("Grace Hopper")
		status.Set(AvatarOnline)
	})
	app.Settle()

	root = app.Find("id:reactive-avatar")
	if root.ID != rootID {
		t.Fatalf("avatar remounted: view %d -> %d", rootID, root.ID)
	}
	app.Find("role:image Grace Hopper")
	app.Find("text:GH")
	if len(root.Children) != 2 {
		t.Fatalf("online avatar holds %d views, want fallback and status dot", len(root.Children))
	}
	dot := root.Children[1]
	dotID := dot.ID
	if dot.Style.Hidden || dot.Style.Background != p.Up {
		t.Fatalf("AvatarOnline dot = hidden %v bg %#x, want visible %#x", dot.Style.Hidden, dot.Style.Background, p.Up)
	}

	// Switch to offline status and supply an image source.
	app.Post(func() {
		status.Set(AvatarOffline)
		img.Set(core.Src("https://example.com/grace.png"))
	})
	app.Settle()

	root = app.Find("id:reactive-avatar")
	if root.ID != rootID {
		t.Fatalf("avatar remounted on image update: view %d -> %d", rootID, root.ID)
	}
	if len(root.Children) != 3 {
		t.Fatalf("avatar with photo holds %d views, want fallback, image, and dot", len(root.Children))
	}
	if root.Children[2].ID != dotID || root.Children[2].Style.Hidden || root.Children[2].Style.Background != p.Faint {
		t.Fatalf("status dot remounted or wrong on offline: id %d->%d hidden=%v bg=%#x want=%#x", dotID, root.Children[2].ID, root.Children[2].Style.Hidden, root.Children[2].Style.Background, p.Faint)
	}
	app.Load(viewOf(root.Children[1]), core.Size{Width: 64, Height: 64})
	if app.Exists("text:GH") {
		t.Fatal("initials still show after reactive photo loaded")
	}

	// Clearing the image restores the reactive initials fallback in place and hides the dot.
	app.Post(func() {
		name.Set("Alan Turing")
		img.Set(core.ImageSource{})
		status.Set(AvatarNoStatus)
	})
	app.Settle()

	root = app.Find("id:reactive-avatar")
	if root.ID != rootID {
		t.Fatalf("avatar remounted on clear: view %d -> %d", rootID, root.ID)
	}
	app.Find("role:image Alan Turing")
	app.Find("text:AT")
	if last := root.Children[len(root.Children)-1]; last.ID == dotID && !last.Style.Hidden {
		t.Fatal("AvatarNoStatus left status dot visible")
	}
}

// TestAvatarReactiveInRecycledList verifies ui.Avatar updates in place inside
// recycled ui.List cells without core.Dynamic or reuse-churn warnings.
func TestAvatarReactiveInRecycledList(t *testing.T) {
	var logBuf bytes.Buffer
	oldOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(oldOut)

	type member struct {
		name   string
		img    core.ImageSource
		status AvatarStatus
	}
	members := make([]member, 200)
	for i := range members {
		st := AvatarNoStatus
		switch i % 3 {
		case 1:
			st = AvatarOnline
		case 2:
			st = AvatarOffline
		}
		var img core.ImageSource
		if i%4 == 0 {
			img = core.Src(fmt.Sprintf("https://example.com/u%d.png", i))
		}
		members[i] = member{
			name:   fmt.Sprintf("User%03d Member%03d", i, i),
			img:    img,
			status: st,
		}
	}

	built := 0
	app, _ := start(t, desktopEnv, func(cx *core.Scope) core.Node {
		return List{
			TestID:        "avatar-list",
			Count:         func() int { return len(members) },
			EstimatedSize: 44,
			Row: func(cx *core.Scope, r core.ListRow) core.Node {
				built++
				return core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Height: core.Pt(44)},
					Children: []core.Node{
						Avatar{
							Size:       28,
							NameFunc:   func() string { return members[r.Index()].name },
							ImageFunc:  func() core.ImageSource { return members[r.Index()].img },
							StatusFunc: func() AvatarStatus { return members[r.Index()].status },
						},
						core.Text{ContentFunc: func() string { return members[r.Index()].name }},
					},
				}
			},
			Style: core.Style{Height: core.Pt(240)},
		}
	})

	initialBuilt := built
	if initialBuilt == 0 {
		t.Fatal("expected initial list cells to build")
	}
	app.Find("role:image User000 Member000")

	for range 12 {
		app.Scroll("id:avatar-list", 300)
		app.Settle()
	}
	if app.Exists("role:image User000 Member000") {
		t.Fatal("expected list to have scrolled past row 0")
	}
	if len(app.Query("role:image /User0/")) == 0 {
		t.Fatal("expected recycled avatars to reflect scrolled rows")
	}

	if built > 25 {
		t.Fatalf("built %d cells (initial %d), expected in-place recycling", built, initialBuilt)
	}
	if out := logBuf.String(); strings.Contains(out, "while reusing") {
		t.Fatalf("unexpected reuse-churn warning: %q", out)
	}
}
