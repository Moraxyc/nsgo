package pcmoutput

import (
	"time"

	"github.com/nsgo-dev/nsgo/internal/driver"
	"github.com/nsgo-dev/nsgo/internal/syswait"
)

// OpenWait bounds how long an output may take to open, finding its device included. The slowest healthy ones are sleeping Bluetooth outputs. On Linux, BlueZ gives a headset 6 seconds to answer (REQ_TIMEOUT in its avdtp.c), which PulseAudio waits for before it opens the stream, and the sound server's first open of a USB output took 2.2 seconds where the others took some 10 milliseconds. Apple and Microsoft document no limit of their own; the longest IAudioClient::Initialize reported to Microsoft that still returned took 5 to 7 seconds (learn.microsoft.com/answers/questions/1374565).
const OpenWait = 8 * time.Second

// Open returns what open does, or an error once limit has passed or quitting closes. An output that opens after that is closed at once.
//
// The system can hang in open for good: PipeWire's ALSA plugin does before 1.6.12 without a server to reach (pipewire#5581), and with a server that never connects the stream to an output.
func Open(limit time.Duration, quitting <-chan struct{}, open func() (driver.AudioOutput, error)) (driver.AudioOutput, error) {
	return syswait.Within("nsgo: audio: the output", limit, quitting, open, func(output driver.AudioOutput, err error) {
		if err == nil {
			output.Close()
		}
	})
}
