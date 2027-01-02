package android

import (
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/testhost"
)

// javaMethod is the source of the method in source that starts with signature, through its closing brace.
func javaMethod(t *testing.T, source, signature string) string {
	t.Helper()
	_, rest, ok := strings.Cut(source, "\n    "+signature)
	body, _, found := strings.Cut(rest, "\n    }\n")
	if !ok || !found {
		t.Fatalf("the source has no %q", signature)
	}
	return signature + body + "\n    }\n"
}

// TestSoundTrackFramesMatchTheDriver runs on a JVM the runtime's choice of a static AudioTrack for a sound voice SoundPool cannot play, and where it loops and starts that track, against driver.AudioLoopFrames and driver.AudioStartFrame, which every other backend follows: a voice SoundPool plays from frame 0 over its whole buffer never takes a track, every other voice does, and the track's loop points and head are the driver's frames.
func TestSoundTrackFramesMatchTheDriver(t *testing.T) {
	testhost.RequireSource(t)
	data, err := os.ReadFile("java/dev/oneo/nsgo/Audio.java")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	var methods strings.Builder
	for _, signature := range []string{
		"static boolean needsTrack(", "static long frame(", "static int[] loopFrames(", "static int startFrame(", "static boolean position(",
	} {
		methods.WriteString("    " + javaMethod(t, source, signature))
	}

	var checks strings.Builder
	offsets := []time.Duration{-time.Second, 0, 1, 20 * time.Microsecond, 250 * time.Millisecond, 999999 * time.Microsecond, time.Second, 1250 * time.Millisecond, time.Hour, math.MaxInt64}
	regions := [][2]time.Duration{
		{0, 0}, {250 * time.Millisecond, 750 * time.Millisecond}, {250 * time.Millisecond, 0}, {0, 750 * time.Millisecond}, {2 * time.Second, 0},
		{500 * time.Millisecond, 250 * time.Millisecond}, {0, time.Second}, {0, 5 * time.Second}, {-time.Second, -time.Second}, {1, 0},
	}
	buffers := []struct{ total, rate int }{{48000, 48000}, {52920, 44100}, {9600, 8000}}
	for _, b := range buffers {
		duration := time.Duration(b.total) * time.Second / time.Duration(b.rate)
		for _, r := range regions {
			from, to := driver.AudioLoopFrames(r[0], r[1], b.total, b.rate)
			fmt.Fprintf(&checks, "        region(%dL, %dL, %d, %d, %d, %d);\n", r[0], r[1], b.total, b.rate, from, to)
			for _, offset := range offsets {
				for _, loop := range []bool{false, true} {
					lo, hi := 0, b.total
					if loop {
						lo, hi = from, to
					}
					frame, ok := driver.AudioStartFrame(offset, loop, lo, hi, b.total, b.rate)
					want := frame
					if !ok {
						want = -1
					}
					fmt.Fprintf(&checks, "        start(%dL, %v, %d, %d, %d, %d, %d);\n", offset, loop, lo, hi, b.total, b.rate, want)
					// SoundPool plays a voice exactly only from frame 0 over the whole buffer, and the plain voice it always played stays with it.
					soundPool := ok && frame == 0 && (!loop || from == 0 && to == b.total)
					plain := offset <= 0 && (!loop || r[0] <= 0 && r[1] <= 0)
					fmt.Fprintf(&checks, "        needs(%dL, %v, %dL, %dL, %dL, %v, %v);\n", offset, loop, r[0], r[1], duration, !soundPool, plain)
				}
			}
		}
	}

	runJava(t, "SoundTrackCheck", `package dev.oneo.nsgo;
class SoundTrackCheck {
    static class AudioTrack {
        static final int SUCCESS = 0, ERROR_BAD_VALUE = -2;
        final StringBuilder calls = new StringBuilder();
        final int loopResult, headResult;
        AudioTrack(int loopResult, int headResult) {
            this.loopResult = loopResult;
            this.headResult = headResult;
        }
        int setLoopPoints(int start, int end, int count) {
            calls.append("loop ").append(start).append(' ').append(end).append(' ').append(count).append(';');
            return loopResult;
        }
        int setPlaybackHeadPosition(int frame) {
            calls.append("head ").append(frame).append(';');
            return headResult;
        }
    }
`+methods.String()+`
    static void region(long start, long end, int total, int rate, int from, int to) {
        int[] got = loopFrames(start, end, total, rate);
        if (got[0] != from || got[1] != to)
            throw new AssertionError("loopFrames(" + start + ", " + end + ", " + total + ", " + rate + ") = " + got[0] + ".." + got[1] + ", want " + from + ".." + to);
    }
    static void start(long offset, boolean loop, int from, int to, int total, int rate, int want) {
        int got = startFrame(offset, loop, from, to, total, rate);
        if (got != want)
            throw new AssertionError("startFrame(" + offset + ", " + loop + ", " + from + ", " + to + ", " + total + ", " + rate + ") = " + got + ", want " + want);
    }
    static void needs(long offset, boolean loop, long start, long end, long duration, boolean must, boolean plain) {
        boolean got = needsTrack(offset, loop, start, end, duration);
        if (must && !got || plain && got)
            throw new AssertionError("needsTrack(" + offset + ", " + loop + ", " + start + ", " + end + ", " + duration + ") = " + got);
    }
    static void place(int loopResult, int headResult, int from, int to, int frame, boolean loop, boolean want, String calls) {
        AudioTrack track = new AudioTrack(loopResult, headResult);
        boolean got = position(track, from, to, frame, loop);
        if (got != want || !track.calls.toString().equals(calls))
            throw new AssertionError("position(" + from + ", " + to + ", " + frame + ", " + loop + ") = " + got + " after " + track.calls + ", want " + want + " after " + calls);
    }
    public static void main(String[] args) {
`+checks.String()+`
        // The loop points go on before the head, which may start before the loop, and a frame of 0 leaves the head where a new track has it.
        place(0, 0, 12000, 36000, 4800, true, true, "loop 12000 36000 -1;head 4800;");
        place(0, 0, 0, 48000, 0, true, true, "loop 0 48000 -1;");
        place(0, 0, 0, 48000, 12000, false, true, "head 12000;");
        place(0, 0, 0, 48000, 0, false, true, "");
        place(-2, 0, 12000, 36000, 4800, true, false, "loop 12000 36000 -1;");
        place(0, -2, 0, 48000, 12000, false, false, "head 12000;");
        System.out.println("ok");
    }
}
`)
}
