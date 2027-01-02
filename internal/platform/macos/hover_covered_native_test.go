//go:build darwin && !ios

package macos

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/engine"
	"github.com/nsgo-dev/nsgo/internal/platform/apple"
)

// TestPickChecksWindowOcclusionAndOwnership verifies deterministically (without
// depending on desktop window z-order or screen-lock state) that non-moving
// picks, mouseExited:, and mouseEntered: respect window visibility, owned
// overlay panels, and foreign occlusion while keeping moving picks, misses, and
// scripted test hosts free of WindowServer queries.
func TestPickChecksWindowOcclusionAndOwnership(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		var heard []driver.EventKind
		eng := engine.Start(actionEngine{}, func(*core.Scope) core.Node { return core.View{} }, engine.Options{
			Event: func(_ uint32, e driver.Event) {
				if e.Kind == driver.EventMouseEnter || e.Kind == driver.EventMouseLeave {
					heard = append(heard, e.Kind)
				}
			},
		})
		defer eng.Close()

		window := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(100, 100, 300, 200), uint(0), uint(2), false,
		)
		window.Send(sel("setReleasedWhenClosed:"), false)
		s := newSurface(Options{Width: 300, Height: 200}, false)
		s.engine = eng
		s.views = make([]*view, 3)
		s.animator = driver.NewAnimator(func(driver.Event) {})
		s.window = window
		window.Send(sel("setContentView:"), s.native)
		defer func() {
			s.close()
			delete(views, s.native)
			s.native.Send(selRelease)
			window.Send(sel("close"))
			window.Send(selRelease)
		}()

		box := s.create(driver.KindView, 1)
		s.views[1] = box
		box.native.Send(selSetFrame, apple.Rect(0, 0, 120, 200))
		box.frame, box.framed = driver.Bounds{Size: driver.Size{Width: 120, Height: 200}}, true
		s.native.Send(selAddSubview, box.native)
		box.setEvents(1<<driver.EventMouseEnter | 1<<driver.EventMouseLeave)
		defer s.delete(box, false)

		toWin := func(x, y float64) apple.CGPoint {
			return objc.Send[apple.CGPoint](s.native, sel("convertPoint:toView:"), apple.CGPoint{X: x, Y: y}, objc.ID(0))
		}
		on := toWin(60, 100)
		off := toWin(220, 100)
		outside := toWin(400, 100)
		s.setTestPointer(on)

		winNum := objc.Send[int](window, sel("windowNumber"))
		var front int
		var calls int
		prevLookup := windowNumberAtPoint
		var below map[int]int // what is under a window, by its number
		windowNumberAtPoint = func(_ apple.CGPoint, under int) int {
			calls++
			if under != 0 {
				return below[under]
			}
			return front
		}
		defer func() { windowNumberAtPoint = prevLookup }()

		// 1. Unordered/hidden window (!isVisible): pickHere misses without querying WindowServer.
		front = winNum
		s.pickHere()
		if box.over || len(heard) != 0 || calls != 0 {
			t.Fatalf("hidden window: over=%t heard=%v calls=%d, want false [] 0", box.over, heard, calls)
		}

		// Order window on screen so isVisible is true.
		window.Send(sel("orderFrontRegardless"))
		if !objc.Send[bool](window, sel("isVisible")) {
			t.Skip("window did not become visible in this session")
		}
		winNum = objc.Send[int](window, sel("windowNumber"))

		// 2. Covered by another window (foreign window number): pickHere does not hover.
		front = winNum + 9999
		calls = 0
		s.pickHere()
		if box.over || len(heard) != 0 || calls != 1 {
			t.Fatalf("covered pickHere: over=%t heard=%v calls=%d, want false [] 1", box.over, heard, calls)
		}

		// 3. Covered mouseEntered: with event != 0 does not hover.
		enterEv := objc.ID(apple.Class("NSEvent")).Send(
			sel("enterExitEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:trackingNumber:userData:"),
			uint(8), on, uint(0), uptime(), winNum, objc.ID(0), 0, 0, uintptr(0),
		)
		mouseEntered(box.native, 0, enterEv)
		if box.over || len(heard) != 0 {
			t.Fatalf("covered mouseEntered: over=%t heard=%v, want false []", box.over, heard)
		}

		// 4. Uncovered (front == winNum): pickHere hovers.
		front = winNum
		calls = 0
		s.pickHere()
		if !box.over || fmt.Sprint(heard) != fmt.Sprint([]driver.EventKind{driver.EventMouseEnter}) || calls != 1 {
			t.Fatalf("uncovered pickHere: over=%t heard=%v calls=%d, want true [enter] 1", box.over, heard, calls)
		}

		// 5. mouseExited: arriving with a point still inside box while covered clears hover.
		front = winNum + 9999
		exitEv := objc.ID(apple.Class("NSEvent")).Send(
			sel("enterExitEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:trackingNumber:userData:"),
			uint(9), on, uint(0), uptime(), winNum, objc.ID(0), 0, 0, uintptr(0),
		)
		mouseExited(box.native, 0, exitEv)
		if box.over || fmt.Sprint(heard) != fmt.Sprint([]driver.EventKind{driver.EventMouseEnter, driver.EventMouseLeave}) {
			t.Fatalf("covered mouseExited: over=%t heard=%v, want false [enter leave]", box.over, heard)
		}

		// 6. Owned overlay panel window number counts as belonging to s.
		panelWin := objc.ID(classWindow).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(100, 100, 100, 100), uint(0), uint(2), false,
		)
		panelWin.Send(sel("setReleasedWhenClosed:"), false)
		defer func() {
			panelWin.Send(sel("close"))
			panelWin.Send(selRelease)
		}()
		panelHost := panelWin.Send(sel("contentView"))
		panelView := s.create(driver.KindView, 2)
		s.views[2] = panelView
		panelView.native.Send(selSetFrame, apple.Rect(0, 0, 100, 100))
		panelView.frame, panelView.framed = driver.Bounds{Size: driver.Size{Width: 100, Height: 100}}, true
		panelView.props = &driver.ViewProps{PointerEvents: driver.PointerEventsNone}
		panelHost.Send(selAddSubview, panelView.native)
		defer s.delete(panelView, false)
		panelNum := objc.Send[int](panelWin, sel("windowNumber"))
		fakePanel := &overlayPanel{s: s, v: panelView, owner: window, panel: panelWin, host: panelHost}
		overlayPanels = append(overlayPanels, fakePanel)
		defer func() {
			for i, p := range overlayPanels {
				if p == fakePanel {
					overlayPanels = append(overlayPanels[:i], overlayPanels[i+1:]...)
					break
				}
			}
		}()
		if !s.ownsWindowNumber(panelNum) || s.ownsWindowNumber(0) || s.ownsWindowNumber(winNum+9999) {
			t.Fatalf("ownsWindowNumber: panel(%d)=%t zero=%t foreign=%t",
				panelNum, s.ownsWindowNumber(panelNum), s.ownsWindowNumber(0), s.ownsWindowNumber(winNum+9999))
		}
		front = panelNum
		s.pickHere()
		if !box.over {
			t.Fatal("owned overlayPanel window number was rejected by pickHere")
		}

		// 6b. A panel just closed, which the WindowServer still finds, does not cover the view below it.
		front = winNum + 9999
		s.pickHere()
		if box.over {
			t.Fatal("covered pickHere before the panel closes left the view hovered")
		}
		panelWin.Send(sel("retain")) // close releases the panel, which the defer above does too
		fakePanel.close()
		front, below = panelNum, map[int]int{panelNum: winNum}
		s.pickHere()
		if !box.over {
			t.Fatal("a panel just closed still covered the view below it")
		}
		below[panelNum] = winNum + 9999
		s.pickHere()
		if box.over {
			t.Fatal("another window below a panel just closed did not cover the view")
		}
		below = nil

		// 7. Pointer outside the window (hit == 0) does not query WindowServer.
		front = winNum + 9999
		calls = 0
		s.setTestPointer(outside)
		s.pickHere()
		if box.over || calls != 0 {
			t.Fatalf("out-of-bounds pickHere: over=%t calls=%d, want false 0", box.over, calls)
		}

		// 8. Moving pick (live NSMouseMoved routed by AppKit) skips WindowServer lookup.
		calls = 0
		s.pick(on, true, true)
		if !box.over || calls != 0 {
			t.Fatalf("moving pick: over=%t calls=%d, want true 0", box.over, calls)
		}

		// 9. Scripted test host (s.test != nil) skips WindowServer lookup.
		s.pick(off, true, true)
		s.test = &testWindow{}
		s.setTestPointer(on)
		calls = 0
		s.pickHere()
		if !box.over || calls != 0 {
			t.Fatalf("scripted test host pickHere: over=%t calls=%d, want true 0", box.over, calls)
		}
	})
}

const coveredHoverRoleEnv = "NSGO_TEST_COVERED_HOVER_ROLE"

// TestCoveredWindowDoesNotHoverOnBackgroundRepick exercises real two-process
// AppKit/WindowServer occlusion on macOS: Process A runs an NSGo window while
// Process B (a separate NSApplication process) covers part of it.
func TestCoveredWindowDoesNotHoverOnBackgroundRepick(t *testing.T) {
	switch os.Getenv(coveredHoverRoleEnv) {
	case "target":
		runCoveredHoverTargetProcess(t)
		return
	case "cover":
		runCoveredHoverCoverProcess(t)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), coveredHoverRoleEnv+"=target", "HOME="+t.TempDir())
	out, err := cmd.CombinedOutput()
	t.Logf("target process output:\n%s", string(out))
	if err != nil {
		t.Fatalf("target process failed: %v", err)
	}
	if strings.Contains(string(out), "--- SKIP:") {
		t.Skip("live WindowServer covered-hover test skipped in target subprocess")
	}
}

func runCoveredHoverCoverProcess(t *testing.T) {
	onMain(func() {
		loadAppKit()
		pool := objc.ID(apple.Class("NSAutoreleasePool")).Send(selNew)
		defer pool.Send(sel("drain"))

		app := nsApp()
		app.Send(sel("setActivationPolicy:"), int(0)) // NSApplicationActivationPolicyRegular
		app.Send(sel("finishLaunching"))

		const styleBorderless = 0
		const backingBuffered = 2
		win := objc.ID(apple.Class("NSWindow")).Send(selAlloc).Send(
			sel("initWithContentRect:styleMask:backing:defer:"),
			apple.Rect(0, 0, 150, 200), uint(styleBorderless), uint(backingBuffered), false,
		)
		win.Send(sel("setReleasedWhenClosed:"), false)
		win.Send(sel("setOpaque:"), true)
		win.Send(sel("setBackgroundColor:"), objc.ID(apple.Class("NSColor")).Send(sel("grayColor")))
		win.Send(sel("setTitle:"), apple.NSString("nsgo-cover-process"))

		winNum := objc.Send[int](win, sel("windowNumber"))
		fmt.Printf("READY %d %d\n", os.Getpid(), winNum)

		go func() {
			sc := bufio.NewScanner(os.Stdin)
			for sc.Scan() {
				line := strings.TrimSpace(sc.Text())
				if line == "" {
					continue
				}
				fields := strings.Fields(line)
				switch fields[0] {
				case "show":
					if len(fields) != 6 {
						fmt.Println("ERR bad show args")
						continue
					}
					x, _ := strconv.ParseFloat(fields[1], 64)
					y, _ := strconv.ParseFloat(fields[2], 64)
					w, _ := strconv.ParseFloat(fields[3], 64)
					h, _ := strconv.ParseFloat(fields[4], 64)
					activate := fields[5] == "1"
					var gotNum int
					var active bool
					done := make(chan struct{})
					apple.OnMain(func() {
						defer close(done)
						win.Send(sel("setFrame:display:"), apple.Rect(x, y, w, h), true)
						if activate {
							app.Send(sel("activateIgnoringOtherApps:"), true)
							win.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
						} else {
							win.Send(sel("orderFrontRegardless"))
						}
						win.Send(sel("displayIfNeeded"))
						gotNum = objc.Send[int](win, sel("windowNumber"))
						active = objc.Send[bool](app, sel("isActive"))
					})
					<-done
					fmt.Printf("OK %d %t\n", gotNum, active)
				case "hide":
					done := make(chan struct{})
					apple.OnMain(func() {
						defer close(done)
						win.Send(sel("orderOut:"), objc.ID(0))
					})
					<-done
					fmt.Println("OK 0")
				case "active":
					var active bool
					done := make(chan struct{})
					apple.OnMain(func() {
						defer close(done)
						active = objc.Send[bool](app, sel("isActive"))
					})
					<-done
					fmt.Printf("ACTIVE %t\n", active)
				case "quit":
					apple.OnMain(func() {
						win.Send(sel("close"))
						app.Send(sel("terminate:"), objc.ID(0))
					})
					return
				default:
					fmt.Printf("ERR unknown cmd %q\n", fields[0])
				}
			}
			apple.OnMain(func() {
				win.Send(sel("close"))
				app.Send(sel("terminate:"), objc.ID(0))
			})
		}()

		app.Send(sel("run"))
	})
}

type coverProc struct {
	cmd *exec.Cmd
	in  *bufio.Writer
	out *bufio.Scanner
	pid int
	win int
}

func startCoverProc(t *testing.T, testName string) (*coverProc, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^"+testName+"$")
	cmd.Env = append(os.Environ(), coveredHoverRoleEnv+"=cover", "HOME="+t.TempDir())
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "READY ") {
			parts := strings.Fields(line)
			pid, _ := strconv.Atoi(parts[1])
			winNum, _ := strconv.Atoi(parts[2])
			return &coverProc{cmd: cmd, in: bufio.NewWriter(stdin), out: sc, pid: pid, win: winNum}, nil
		}
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil, errors.New("cover process did not become ready")
}

func (c *coverProc) send(line string) (string, error) {
	if _, err := fmt.Fprintln(c.in, line); err != nil {
		return "", err
	}
	if err := c.in.Flush(); err != nil {
		return "", err
	}
	for c.out.Scan() {
		txt := strings.TrimSpace(c.out.Text())
		if strings.HasPrefix(txt, "OK") || strings.HasPrefix(txt, "ACTIVE") || strings.HasPrefix(txt, "ERR") {
			return txt, nil
		}
	}
	return "", errors.New("cover process stdout closed")
}

func (c *coverProc) close() {
	_, _ = fmt.Fprintln(c.in, "quit")
	_ = c.in.Flush()
	done := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = c.cmd.Process.Kill()
		<-done
	}
}

func runCoveredHoverTargetProcess(t *testing.T) {
	const title = "nsgo-covered-hover-target"
	var (
		appScope   *core.Scope
		revSig     *core.Signal[int]
		freshSig   *core.Signal[bool]
		leftEnter  atomic.Int32
		leftLeave  atomic.Int32
		rightEnter atomic.Int32
		rightLeave atomic.Int32
		freshEnter atomic.Int32
		freshLeave atomic.Int32
	)

	app := core.AppRoot(func(cx *core.Scope) {
		appScope = cx
		revSig = core.NewSignal(cx, 0)
		freshSig = core.NewSignal(cx, false)
		cx.SetMainView(func(cx *core.Scope) core.Node {
			desktop.SetTitle(cx, title)
			return core.View{
				TestID: "root",
				Style:  core.Style{Width: core.Pt(300), Height: core.Pt(200), Direction: core.Row},
				Children: []core.Node{
					core.View{
						TestID: "left",
						StyleFunc: func() core.Style {
							pad := core.Points(revSig.Get()%4 + 1)
							return core.Style{
								Width:      core.Pt(150),
								Height:     core.Pt(200),
								Padding:    core.All(pad),
								Background: core.RGB(0xddeeff),
							}
						},
						OnMouseEnter: func(core.MouseEvent) { leftEnter.Add(1) },
						OnMouseLeave: func(core.MouseEvent) { leftLeave.Add(1) },
					},
					core.View{
						TestID: "right",
						StyleFunc: func() core.Style {
							pad := core.Points(revSig.Get()%4 + 1)
							return core.Style{
								Width:      core.Pt(150),
								Height:     core.Pt(200),
								Padding:    core.All(pad),
								Background: core.RGB(0xeeddff),
							}
						},
						OnMouseEnter: func(core.MouseEvent) { rightEnter.Add(1) },
						OnMouseLeave: func(core.MouseEvent) { rightLeave.Add(1) },
						Children: []core.Node{
							core.View{
								TestID: "layout-probe",
								Style: core.Style{
									Width:  core.Pt(20),
									Height: core.Pt(16),
								},
							},
							core.Dynamic(func(*core.Scope) core.Node {
								if !freshSig.Get() {
									return nil
								}
								return core.View{
									TestID: "fresh",
									StyleFunc: func() core.Style {
										pad := core.Points(revSig.Get()%4 + 1)
										return core.Style{
											FlexGrow:   1,
											Width:      core.Pct(100),
											Padding:    core.All(pad),
											Background: core.RGB(0xffeedd),
										}
									},
									OnMouseEnter: func(core.MouseEvent) { freshEnter.Add(1) },
									OnMouseLeave: func(core.MouseEvent) { freshLeave.Add(1) },
								}
							}),
						},
					},
				},
			}
		})
	})

	type outcome struct {
		skip string
		err  error
	}
	done := make(chan outcome, 1)

	go func() {
		defer apple.OnMain(finish)

		onMainSync := func(fn func()) {
			ch := make(chan struct{})
			apple.OnMain(func() {
				defer close(ch)
				fn()
			})
			<-ch
		}

		frontWinAt := func(pt apple.CGPoint) int {
			var n int
			onMainSync(func() {
				n = objc.Send[int](objc.ID(apple.Class("NSWindow")),
					sel("windowNumberAtPoint:belowWindowWithWindowNumber:"), pt, 0)
			})
			return n
		}

		waitUntil := func(timeout time.Duration, cond func() bool) bool {
			deadline := time.Now().Add(timeout)
			for time.Now().Before(deadline) {
				if cond() {
					return true
				}
				time.Sleep(15 * time.Millisecond)
			}
			return cond()
		}

		var surf *surface
		var leftV, rightV, probeV *view
		if !waitUntil(5*time.Second, func() bool {
			var ok bool
			onMainSync(func() {
				for s := range surfaces {
					if s.window == 0 || apple.GoString(s.window.Send(sel("title"))) != title {
						continue
					}
					var l, r, p *view
					for _, v := range s.views {
						if v == nil || !v.framed {
							continue
						}
						switch v.viewProps().TestID {
						case "left":
							l = v
						case "right":
							r = v
						case "layout-probe":
							p = v
						}
					}
					if l != nil && r != nil && p != nil && !s.showFirst && objc.Send[bool](s.window, sel("isVisible")) {
						surf, leftV, rightV, probeV = s, l, r, p
						ok = true
						return
					}
				}
			})
			return ok
		}) {
			done <- outcome{err: errors.New("target NSGo window did not mount and show")}
			return
		}

		cover, err := startCoverProc(t, "TestCoveredWindowDoesNotHoverOnBackgroundRepick")
		if err != nil {
			done <- outcome{err: err}
			return
		}
		defer cover.close()

		var (
			winA          int
			mouseScreen   apple.CGPoint
			pointerWinLoc apple.CGPoint
			leftCenterPt  apple.CGPoint
			contentRect   apple.CGRect
		)
		onMainSync(func() {
			nsApp().Send(sel("activateIgnoringOtherApps:"), true)
			surf.window.Send(sel("makeKeyAndOrderFront:"), objc.ID(0))
			// The test's pointer rests over the right half's center (225, 100). The windows stay in the half of the screen the real mouse is not in, whose own enters and exits would decide the result.
			mouse := objc.Send[apple.CGPoint](objc.ID(apple.Class("NSEvent")), sel("mouseLocation"))
			screen := objc.Send[apple.CGRect](objc.ID(apple.Class("NSScreen")).Send(sel("mainScreen")), sel("visibleFrame"))
			mouseScreen = apple.CGPoint{X: screen.Origin.X + screen.Size.Width/4, Y: screen.Origin.Y + screen.Size.Height/2}
			if mouse.X < screen.Origin.X+screen.Size.Width/2 {
				mouseScreen.X += screen.Size.Width / 2
			}
			wantContent := apple.Rect(mouseScreen.X-225, mouseScreen.Y-100, 300, 200)
			frameRect := objc.Send[apple.CGRect](surf.window, sel("frameRectForContentRect:"), wantContent)
			surf.window.Send(sel("setFrame:display:"), frameRect, true)
			actualFrame := objc.Send[apple.CGRect](surf.window, sel("frame"))
			contentRect = objc.Send[apple.CGRect](surf.window, sel("contentRectForFrameRect:"), actualFrame)
			winA = objc.Send[int](surf.window, sel("windowNumber"))

			pointerWinLoc = objc.Send[apple.CGPoint](surf.native, sel("convertPoint:toView:"), apple.CGPoint{X: 225, Y: 100}, objc.ID(0))
			surf.setTestPointer(pointerWinLoc)
			mouseScreen = objc.Send[apple.CGPoint](surf.window, sel("convertPointToScreen:"), pointerWinLoc)
			leftLocal := objc.Send[apple.CGPoint](surf.native, sel("convertPoint:toView:"), apple.CGPoint{X: 75, Y: 100}, objc.ID(0))
			leftCenterPt = objc.Send[apple.CGPoint](surf.window, sel("convertPointToScreen:"), leftLocal)
		})

		t.Logf("setup: pidA=%d winA=%d pidB=%d winB=%d mouseScreen=(%.1f,%.1f) contentRect=%+v",
			os.Getpid(), winA, cover.pid, cover.win, mouseScreen.X, mouseScreen.Y, contentRect)

		if !waitUntil(2*time.Second, func() bool { return frontWinAt(mouseScreen) == winA }) {
			done <- outcome{skip: fmt.Sprintf("WindowServer did not expose target winA=%d at (%.1f,%.1f); front=%d",
				winA, mouseScreen.X, mouseScreen.Y, frontWinAt(mouseScreen))}
			return
		}

		triggerLayoutRepick := func(nextRev int, showFresh *bool) error {
			var before uint64
			var beforeFrame driver.Bounds
			onMainSync(func() {
				before = surf.batch
				beforeFrame = probeV.frame
			})
			appScope.Post(func() {
				if showFresh != nil {
					freshSig.Set(*showFresh)
				}
				revSig.Set(nextRev)
			})
			if !waitUntil(2*time.Second, func() bool {
				var cur uint64
				var curFrame driver.Bounds
				onMainSync(func() {
					cur = surf.batch
					curFrame = probeV.frame
				})
				return cur > before && curFrame != beforeFrame
			}) {
				var cur uint64
				var curFrame driver.Bounds
				onMainSync(func() {
					cur = surf.batch
					curFrame = probeV.frame
				})
				return fmt.Errorf("layout repick rev=%d did not commit observable frame change: batch=%d(before=%d) probeFrame=%+v(before=%+v)",
					nextRev, cur, before, curFrame, beforeFrame)
			}
			time.Sleep(80 * time.Millisecond)
			return nil
		}

		readState := func() (lOver, rOver, fOver, active bool, occ uint) {
			onMainSync(func() {
				lOver = leftV.over
				rOver = rightV.over
				for _, v := range surf.views {
					if v != nil && v.viewProps().TestID == "fresh" {
						fOver = v.over
					}
				}
				active = objc.Send[bool](nsApp(), sel("isActive"))
				occ = objc.Send[uint](surf.window, sel("occlusionState"))
			})
			return
		}

		const windowOcclusionVisible uint = 1 << 1 // NSWindowOcclusionStateVisible

		// Stage 1: Foreground active window, uncovered -> normal hover on right.
		if err := triggerLayoutRepick(1, nil); err != nil {
			done <- outcome{err: fmt.Errorf("stage1: %w", err)}
			return
		}
		leftOver, rightOver, _, appActive, _ := readState()
		t.Logf("stage1 (foreground): active=%t leftOver=%t rightOver=%t rightEnter=%d rightLeave=%d",
			appActive, leftOver, rightOver, rightEnter.Load(), rightLeave.Load())
		if !rightOver || leftOver || rightEnter.Load() < 1 {
			done <- outcome{err: fmt.Errorf("stage1 foreground: leftOver=%t rightOver=%t rightEnter=%d, want right hovered only",
				leftOver, rightOver, rightEnter.Load())}
			return
		}
		// A login session switched to the background calls every window occluded, so the partial cover below cannot be told from a full one.
		if !waitUntil(3*time.Second, func() bool {
			_, _, _, _, occ := readState()
			return occ&windowOcclusionVisible != 0
		}) {
			done <- outcome{skip: "WindowServer calls the uncovered window occluded, as in a session switched to the background"}
			return
		}

		// Stage 2: Activate Process B covering ONLY Window A's left half; pointer over right half stays uncovered.
		// Unfocused window visible region must STILL hover and must NOT steal focus.
		resp, err := cover.send(fmt.Sprintf("show %.1f %.1f %.1f %.1f 1",
			contentRect.Origin.X-20, contentRect.Origin.Y-20, 160.0, contentRect.Size.Height+40))
		if err != nil {
			done <- outcome{err: fmt.Errorf("stage2 show cover: %w", err)}
			return
		}
		t.Logf("stage2 cover left-only resp: %s", resp)
		if !waitUntil(3*time.Second, func() bool {
			_, _, _, active, _ := readState()
			return !active && frontWinAt(leftCenterPt) == cover.win && frontWinAt(mouseScreen) == winA
		}) {
			_, _, _, active, _ := readState()
			if frontWinAt(leftCenterPt) != cover.win {
				done <- outcome{skip: fmt.Sprintf("WindowServer did not expose cover winB=%d at left point (front=%d)",
					cover.win, frontWinAt(leftCenterPt))}
				return
			}
			done <- outcome{err: fmt.Errorf("stage2 preconditions not met: activeA=%t frontLeft=%d(want %d) frontRight=%d(want %d)",
				active, frontWinAt(leftCenterPt), cover.win, frontWinAt(mouseScreen), winA)}
			return
		}
		if err := triggerLayoutRepick(2, nil); err != nil {
			done <- outcome{err: fmt.Errorf("stage2: %w", err)}
			return
		}
		_, rightOver, _, appActive, _ = readState()
		t.Logf("stage2 (unfocused uncovered): activeA=%t rightOver=%t rightEnter=%d rightLeave=%d frontRight=%d",
			appActive, rightOver, rightEnter.Load(), rightLeave.Load(), frontWinAt(mouseScreen))
		if !rightOver {
			done <- outcome{err: errors.New("stage2 unfocused visible region lost hover")}
			return
		}
		if appActive {
			done <- outcome{err: errors.New("stage2 unfocused hover stole focus back to Process A")}
			return
		}

		// Stage 3: Move Process B's window to cover ONLY Window A's right half (covering the pointer at mouseScreen),
		// leaving Window A's left half visible (partial occlusion).
		resp, err = cover.send(fmt.Sprintf("show %.1f %.1f %.1f %.1f 1",
			contentRect.Origin.X+150, contentRect.Origin.Y-20, 170.0, contentRect.Size.Height+40))
		if err != nil {
			done <- outcome{err: fmt.Errorf("stage3 move cover: %w", err)}
			return
		}
		t.Logf("stage3 cover right-only resp: %s", resp)
		if !waitUntil(3*time.Second, func() bool {
			_, _, _, active, occ := readState()
			return !active && frontWinAt(mouseScreen) == cover.win && frontWinAt(leftCenterPt) == winA && occ&windowOcclusionVisible != 0
		}) {
			_, _, _, active, occ := readState()
			done <- outcome{err: fmt.Errorf("stage3 preconditions not met: activeA=%t frontRight=%d(want %d) frontLeft=%d(want %d) occ=%#x",
				active, frontWinAt(mouseScreen), cover.win, frontWinAt(leftCenterPt), winA, occ)}
			return
		}
		_, rightOverAfterCover, _, _, occ3 := readState()
		t.Logf("stage3a (right after cover, before layout repick): rightOver=%t rightEnter=%d rightLeave=%d occVisible=%t",
			rightOverAfterCover, rightEnter.Load(), rightLeave.Load(), occ3&windowOcclusionVisible != 0)

		// Background layout repick while covered must keep/clear hover without re-entering.
		enterBefore3b := rightEnter.Load()
		if err := triggerLayoutRepick(3, nil); err != nil {
			done <- outcome{err: fmt.Errorf("stage3b: %w", err)}
			return
		}
		_, rightOver, _, appActive, _ = readState()
		enterAfterCover := rightEnter.Load()
		t.Logf("stage3b (after 1st covered layout repick): activeA=%t rightOver=%t rightEnter=%d rightLeave=%d",
			appActive, rightOver, enterAfterCover, rightLeave.Load())
		if rightOver || rightLeave.Load() < 1 || enterAfterCover != enterBefore3b {
			done <- outcome{err: fmt.Errorf("stage3b covered pointer stayed hovered or re-entered after layout repick (rightOver=%t rightEnter=%d want=%d rightLeave=%d)",
				rightOver, enterAfterCover, enterBefore3b, rightLeave.Load())}
			return
		}

		// Mounting a brand-new hoverable view + repeated background layout updates under the covered pointer
		// must NOT falsely trigger OnMouseEnter on either right or fresh.
		showFresh := true
		if err := triggerLayoutRepick(4, &showFresh); err != nil {
			done <- outcome{err: fmt.Errorf("stage3c mount fresh: %w", err)}
			return
		}
		if err := triggerLayoutRepick(5, nil); err != nil {
			done <- outcome{err: fmt.Errorf("stage3c repeat repick: %w", err)}
			return
		}
		var freshMounted, freshCoversPointer bool
		onMainSync(func() {
			for _, v := range surf.views {
				if v != nil && v.framed && v.viewProps().TestID == "fresh" {
					freshMounted = true
					freshCoversPointer = covers(v, surf.hitAt(pointerWinLoc))
					break
				}
			}
		})
		if !freshMounted || !freshCoversPointer {
			done <- outcome{err: fmt.Errorf("stage3c fresh view did not mount under pointer: mounted=%t coversPointer=%t",
				freshMounted, freshCoversPointer)}
			return
		}
		_, rightOver, freshOver, appActive, _ := readState()
		t.Logf("stage3c (fresh view + repeated covered repicks): activeA=%t rightOver=%t freshOver=%t rightEnter=%d(want %d) freshEnter=%d(want 0)",
			appActive, rightOver, freshOver, rightEnter.Load(), enterAfterCover, freshEnter.Load())
		if rightOver || freshOver || rightEnter.Load() != enterAfterCover || freshEnter.Load() != 0 {
			done <- outcome{err: fmt.Errorf("stage3c covered background repick falsely triggered hover: rightOver=%t freshOver=%t rightEnter=%d(want %d) freshEnter=%d(want 0)",
				rightOver, freshOver, rightEnter.Load(), enterAfterCover, freshEnter.Load())}
			return
		}
		if appActive || frontWinAt(mouseScreen) != cover.win {
			done <- outcome{err: fmt.Errorf("stage3c focus/z-order regressed: activeA=%t frontRight=%d(want %d)",
				appActive, frontWinAt(mouseScreen), cover.win)}
			return
		}

		// Stage 4: Move Process B's window off the right half while keeping Process B active (Process A unfocused).
		resp, err = cover.send(fmt.Sprintf("show %.1f %.1f %.1f %.1f 1",
			contentRect.Origin.X-20, contentRect.Origin.Y-20, 140.0, contentRect.Size.Height+40))
		if err != nil {
			done <- outcome{err: fmt.Errorf("stage4 uncover: %w", err)}
			return
		}
		t.Logf("stage4 uncover resp: %s", resp)
		if !waitUntil(3*time.Second, func() bool {
			return frontWinAt(mouseScreen) == winA
		}) {
			done <- outcome{err: fmt.Errorf("stage4 right half did not become uncovered: frontRight=%d want=%d",
				frontWinAt(mouseScreen), winA)}
			return
		}
		_, overAuto, freshAuto, activeAuto, _ := readState()
		t.Logf("stage4a (after uncover, before layout repick / mouse move): activeA=%t autoRight=%t autoFresh=%t rightEnter=%d freshEnter=%d",
			activeAuto, overAuto, freshAuto, rightEnter.Load(), freshEnter.Load())

		// Trigger a layout repick while uncovered (Process A still unfocused): both right and fresh stay/recover hovered without stealing focus.
		if err := triggerLayoutRepick(6, nil); err != nil {
			done <- outcome{err: fmt.Errorf("stage4b: %w", err)}
			return
		}
		_, rightOver, freshOver, appActive, _ = readState()
		t.Logf("stage4b (after uncover + layout repick): activeA=%t rightOver=%t freshOver=%t rightEnter=%d freshEnter=%d",
			appActive, rightOver, freshOver, rightEnter.Load(), freshEnter.Load())
		if !rightOver || !freshOver || rightEnter.Load() <= enterAfterCover || freshEnter.Load() < 1 {
			done <- outcome{err: fmt.Errorf("stage4b hover did not recover after uncover: rightOver=%t freshOver=%t rightEnter=%d(before=%d) freshEnter=%d",
				rightOver, freshOver, rightEnter.Load(), enterAfterCover, freshEnter.Load())}
			return
		}
		if appActive {
			done <- outcome{err: errors.New("stage4b hover recovery stole focus back to Process A")}
			return
		}

		// Stage 5: Measure windowNumberAtPoint latency on real WindowServer.
		var elapsed time.Duration
		onMainSync(func() {
			nsWin := objc.ID(apple.Class("NSWindow"))
			selAt := sel("windowNumberAtPoint:belowWindowWithWindowNumber:")
			start := time.Now()
			for range 1000 {
				_ = objc.Send[int](nsWin, selAt, mouseScreen, 0)
			}
			elapsed = time.Since(start)
		})
		t.Logf("perf: 1000x windowNumberAtPoint took %v (%.1f us/call)",
			elapsed, float64(elapsed.Microseconds())/1000.0)

		done <- outcome{}
	}()

	onMain(func() {
		Run(app, Options{Title: title, Width: 300, Height: 200})
	})

	res := <-done
	if res.skip != "" {
		t.Skip(res.skip)
	}
	if res.err != nil {
		t.Fatal(res.err)
	}
}
