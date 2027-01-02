package sequence

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// WAV reads the header of a WAV source and returns a PCM Source for Prepare.
// It supports mono and stereo integer PCM (8, 16, 24, and 32-bit), 32-bit
// IEEE floating-point WAV, and WAVE_FORMAT_EXTENSIBLE forms of both.
// Resampling to sampleRate uses linear interpolation with no low-pass filter,
// so downsampling (for example, 96 kHz to 48 kHz) can alias. Open must return
// a fresh reader for each call. Call WAV away from the UI thread when opening
// the file can block.
func WAV(ctx context.Context, open func(context.Context) (io.ReadSeekCloser, error), sampleRate int) (Source, error) {
	if open == nil || !pcmRate(sampleRate) {
		return Source{}, errors.New("audio sequence: invalid WAV opener or output rate")
	}
	if err := ctx.Err(); err != nil {
		return Source{}, err
	}
	r, err := open(ctx)
	if err != nil {
		return Source{}, err
	}
	if r == nil {
		return Source{}, errors.New("audio sequence: WAV source returned no reader")
	}
	file, err := waveHeader(r)
	_ = r.Close()
	if err != nil {
		return Source{}, err
	}
	frames := (file.frames*int64(sampleRate) + int64(file.rate) - 1) / int64(file.rate)
	return Source{
		Frames: frames,
		Open: func(ctx context.Context, start int64) (Reader, error) {
			r, err := open(ctx)
			if err != nil {
				return nil, err
			}
			if r == nil {
				return nil, errors.New("audio sequence: WAV source returned no reader")
			}
			wave, err := newWaveReader(r, file, sampleRate, frames, start)
			if err != nil {
				_ = r.Close()
				return nil, err
			}
			return wave, nil
		},
	}, nil
}

func pcmRate(rate int) bool { return rate >= 4000 && rate <= 768000 }

type waveFile struct {
	data, frames int64
	rate         int
	channels     int
	bytes        int
	float        bool
}

const (
	waveFormatPCM        = 1
	waveFormatIEEEFloat  = 3
	waveFormatExtensible = 0xFFFE
)

var (
	waveSubformatPCM   = [16]byte{0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}
	waveSubformatFloat = [16]byte{0x03, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}
)

func waveHeader(r io.ReadSeeker) (waveFile, error) {
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return waveFile{}, err
	}
	if string(header[:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return waveFile{}, errors.New("audio sequence: invalid RIFF/WAVE header")
	}
	remaining := int64(binary.LittleEndian.Uint32(header[4:])) - 4 // WAVE already read
	var file waveFile
	for offset := int64(12); remaining >= 8; {
		if _, err := io.ReadFull(r, header[:8]); err != nil {
			return waveFile{}, err
		}
		id := string(header[:4])
		length := int64(binary.LittleEndian.Uint32(header[4:]))
		padded := length + length%2
		offset += 8
		remaining -= 8
		if padded > remaining {
			return waveFile{}, errors.New("audio sequence: WAV chunk exceeds its RIFF container")
		}
		switch id {
		case "fmt ":
			if length < 16 {
				return waveFile{}, errors.New("audio sequence: short WAV format chunk")
			}
			var format [40]byte
			n := min(length, int64(len(format)))
			if _, err := io.ReadFull(r, format[:n]); err != nil {
				return waveFile{}, err
			}
			var err error
			file, err = waveFormat(format[:n])
			if err != nil {
				return waveFile{}, err
			}
		case "data":
			alignment := int64(file.bytes * file.channels)
			if alignment == 0 || length == 0 || length%alignment != 0 {
				return waveFile{}, errors.New("audio sequence: invalid WAV data chunk")
			}
			file.data, file.frames = offset, length/alignment
			return file, nil
		}
		offset += padded
		remaining -= padded
		if _, err := r.Seek(offset, io.SeekStart); err != nil {
			return waveFile{}, err
		}
	}
	return waveFile{}, errors.New("audio sequence: WAV data chunk missing")
}

func waveFormat(data []byte) (waveFile, error) {
	format := binary.LittleEndian.Uint16(data[:])
	channels := int(binary.LittleEndian.Uint16(data[2:]))
	rate := int(binary.LittleEndian.Uint32(data[4:]))
	alignment := int(binary.LittleEndian.Uint16(data[12:]))
	bits := int(binary.LittleEndian.Uint16(data[14:]))
	if format == waveFormatExtensible {
		if len(data) < 40 || binary.LittleEndian.Uint16(data[16:]) < 22 {
			return waveFile{}, errors.New("audio sequence: short WAV extensible format chunk")
		}
		validBits := int(binary.LittleEndian.Uint16(data[18:]))
		if validBits > bits {
			return waveFile{}, fmt.Errorf("audio sequence: invalid WAV valid bits %d for %d-bit sample", validBits, bits)
		}
		var subformat [16]byte
		copy(subformat[:], data[24:40])
		switch subformat {
		case waveSubformatPCM:
			format = waveFormatPCM
		case waveSubformatFloat:
			if validBits != 0 && validBits != bits {
				return waveFile{}, fmt.Errorf("audio sequence: invalid WAV valid bits %d for %d-bit float sample", validBits, bits)
			}
			format = waveFormatIEEEFloat
		}
	}
	pcm := format == waveFormatPCM && (bits == 8 || bits == 16 || bits == 24 || bits == 32)
	float := format == waveFormatIEEEFloat && bits == 32
	if (!pcm && !float) || channels < 1 || channels > 2 || !pcmRate(rate) || alignment != channels*bits/8 {
		return waveFile{}, fmt.Errorf("audio sequence: unsupported WAV format %d, %d-bit, %d channels at %d Hz", format, bits, channels, rate)
	}
	return waveFile{rate: rate, channels: channels, bytes: bits / 8, float: float}, nil
}

type waveReader struct {
	file           waveFile
	src            io.Reader
	closer         io.Closer
	buf            [4096]byte
	off, end       int
	previous, next [2]float32
	read, left     int64
	phase, rate    int64
}

func newWaveReader(r io.ReadSeekCloser, file waveFile, rate int, frames, start int64) (*waveReader, error) {
	if start < 0 || start >= frames {
		return nil, errors.New("audio sequence: WAV start is outside the track")
	}
	at, phase := start*int64(file.rate)/int64(rate), start*int64(file.rate)%int64(rate)
	if _, err := r.Seek(file.data+at*int64(file.bytes*file.channels), io.SeekStart); err != nil {
		return nil, err
	}
	w := &waveReader{file: file, src: r, closer: r, read: at, left: frames - start, rate: int64(rate), phase: phase}
	if err := w.advance(); err != nil {
		return nil, err
	}
	if err := w.advance(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *waveReader) readBytes(need int) ([]byte, error) {
	if w.end-w.off >= need {
		p := w.buf[w.off : w.off+need]
		w.off += need
		return p, nil
	}
	rem := copy(w.buf[:], w.buf[w.off:w.end])
	w.off, w.end = 0, rem
	for w.end < need {
		n, err := w.src.Read(w.buf[w.end:])
		w.end += n
		if err != nil {
			if w.end >= need {
				break
			}
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
	}
	p := w.buf[:need]
	w.off = need
	return p, nil
}

func (w *waveReader) decodeFrame(raw []byte) (left, right float32) {
	switch w.file.bytes {
	case 2:
		const inv16 = 1.0 / 32768.0
		left = float32(int16(binary.LittleEndian.Uint16(raw))) * inv16
		if w.file.channels == 1 {
			return left, left
		}
		return left, float32(int16(binary.LittleEndian.Uint16(raw[2:]))) * inv16
	case 1:
		const inv8 = 1.0 / 128.0
		left = float32(int(raw[0])-128) * inv8
		if w.file.channels == 1 {
			return left, left
		}
		return left, float32(int(raw[1])-128) * inv8
	case 3:
		const inv32 = 1.0 / (1 << 31)
		v0 := int32(raw[0])<<8 | int32(raw[1])<<16 | int32(raw[2])<<24
		left = float32(v0) * inv32
		if w.file.channels == 1 {
			return left, left
		}
		v1 := int32(raw[3])<<8 | int32(raw[4])<<16 | int32(raw[5])<<24
		return left, float32(v1) * inv32
	default: // 4
		bits0 := binary.LittleEndian.Uint32(raw)
		if w.file.float {
			left = math.Float32frombits(bits0)
			if w.file.channels == 1 {
				return left, left
			}
			return left, math.Float32frombits(binary.LittleEndian.Uint32(raw[4:]))
		}
		const inv32 = 1.0 / (1 << 31)
		left = float32(int32(bits0)) * inv32
		if w.file.channels == 1 {
			return left, left
		}
		return left, float32(int32(binary.LittleEndian.Uint32(raw[4:]))) * inv32
	}
}

func (w *waveReader) advance() error {
	w.previous = w.next
	if w.read == w.file.frames {
		return nil
	}
	raw, err := w.readBytes(w.file.bytes * w.file.channels)
	if err != nil {
		return err
	}
	w.next[0], w.next[1] = w.decodeFrame(raw)
	w.read++
	return nil
}

func (w *waveReader) refill() {
	rem := copy(w.buf[:], w.buf[w.off:w.end])
	w.off, w.end = 0, rem
	n, _ := w.src.Read(w.buf[w.end:])
	w.end += n
}

func (w *waveReader) decodeBulk(dst []float32, src []byte, frames int) {
	if frames <= 0 {
		return
	}
	dst = dst[:frames*2]
	switch {
	case w.file.bytes == 2 && w.file.channels == 1:
		const inv16 = 1.0 / 32768.0
		src = src[:frames*2]
		i := 0
		for ; i+3 < frames; i += 4 {
			s := src[2*i : 2*i+8 : 2*i+8]
			d := dst[2*i : 2*i+8 : 2*i+8]
			v0 := float32(int16(binary.LittleEndian.Uint16(s[0:2]))) * inv16
			v1 := float32(int16(binary.LittleEndian.Uint16(s[2:4]))) * inv16
			v2 := float32(int16(binary.LittleEndian.Uint16(s[4:6]))) * inv16
			v3 := float32(int16(binary.LittleEndian.Uint16(s[6:8]))) * inv16
			d[0], d[1] = v0, v0
			d[2], d[3] = v1, v1
			d[4], d[5] = v2, v2
			d[6], d[7] = v3, v3
		}
		for ; i < frames; i++ {
			v := float32(int16(binary.LittleEndian.Uint16(src[2*i:]))) * inv16
			dst[2*i], dst[2*i+1] = v, v
		}
	case w.file.bytes == 2 && w.file.channels == 2:
		const inv16 = 1.0 / 32768.0
		src = src[:frames*4]
		i := 0
		for ; i+1 < frames; i += 2 {
			s := src[4*i : 4*i+8 : 4*i+8]
			d := dst[2*i : 2*i+4 : 2*i+4]
			d[0] = float32(int16(binary.LittleEndian.Uint16(s[0:2]))) * inv16
			d[1] = float32(int16(binary.LittleEndian.Uint16(s[2:4]))) * inv16
			d[2] = float32(int16(binary.LittleEndian.Uint16(s[4:6]))) * inv16
			d[3] = float32(int16(binary.LittleEndian.Uint16(s[6:8]))) * inv16
		}
		for ; i < frames; i++ {
			dst[2*i] = float32(int16(binary.LittleEndian.Uint16(src[4*i:]))) * inv16
			dst[2*i+1] = float32(int16(binary.LittleEndian.Uint16(src[4*i+2:]))) * inv16
		}
	case w.file.bytes == 4 && w.file.float && w.file.channels == 2:
		src = src[:frames*8]
		for i := range frames {
			s := src[8*i : 8*i+8 : 8*i+8]
			dst[2*i] = math.Float32frombits(binary.LittleEndian.Uint32(s[0:4]))
			dst[2*i+1] = math.Float32frombits(binary.LittleEndian.Uint32(s[4:8]))
		}
	case w.file.bytes == 4 && w.file.float && w.file.channels == 1:
		src = src[:frames*4]
		for i := range frames {
			v := math.Float32frombits(binary.LittleEndian.Uint32(src[4*i:]))
			dst[2*i], dst[2*i+1] = v, v
		}
	default:
		step := w.file.bytes * w.file.channels
		for i := range frames {
			dst[2*i], dst[2*i+1] = w.decodeFrame(src[i*step:])
		}
	}
}

func (w *waveReader) ReadFrames(out []float32) (int, error) {
	frames := min(w.left, int64(len(out)/2))
	if frames <= 0 {
		return 0, nil
	}
	frameBytes := w.file.bytes * w.file.channels
	if w.phase == 0 && int64(w.file.rate) == w.rate {
		var i int64
		for i < frames {
			rem := frames - i
			maxSafe := min(rem, w.left-1, w.file.frames-w.read)
			if maxSafe >= 2 {
				avail := int64((w.end - w.off) / frameBytes)
				if avail < 2 {
					w.refill()
					avail = int64((w.end - w.off) / frameBytes)
				}
				chunk := min(maxSafe, avail)
				if chunk >= 2 {
					n := int(chunk)
					dst := out[2*i : 2*(i+chunk)]
					dst[0], dst[1] = w.previous[0], w.previous[1]
					dst[2], dst[3] = w.next[0], w.next[1]
					src := w.buf[w.off : w.off+n*frameBytes]
					w.decodeBulk(dst[4:], src, n-2)
					w.previous[0], w.previous[1] = w.decodeFrame(src[(n-2)*frameBytes:])
					w.next[0], w.next[1] = w.decodeFrame(src[(n-1)*frameBytes:])
					w.off += n * frameBytes
					w.read += chunk
					w.left -= chunk
					i += chunk
					continue
				}
			}
			out[2*i] = w.previous[0]
			out[2*i+1] = w.previous[1]
			w.left--
			i++
			if w.left == 0 {
				return int(i), io.EOF
			}
			if err := w.advance(); err != nil {
				return int(i), err
			}
		}
		return int(frames), nil
	}
	invRate := 1 / float32(w.rate)
	out = out[:frames*2]
	prev0, prev1 := w.previous[0], w.previous[1]
	next0, next1 := w.next[0], w.next[1]
	diff0, diff1 := next0-prev0, next1-prev1
	phase := w.phase
	rate := w.rate
	fileRate := int64(w.file.rate)
	eof := frames == w.left
	mono := w.file.channels == 1
	for i := range frames {
		fraction := float32(phase) * invRate
		if mono {
			s := prev0 + diff0*fraction
			out[2*i] = s
			out[2*i+1] = s
		} else {
			out[2*i] = prev0 + diff0*fraction
			out[2*i+1] = prev1 + diff1*fraction
		}
		if eof && i == frames-1 {
			w.previous[0], w.previous[1] = prev0, prev1
			w.next[0], w.next[1] = next0, next1
			w.phase = phase
			w.left = 0
			return int(frames), io.EOF
		}
		phase += fileRate
		if phase >= rate {
			for phase >= rate {
				phase -= rate
				prev0, prev1 = next0, next1
				if w.read < w.file.frames {
					if w.end-w.off >= frameBytes {
						next0, next1 = w.decodeFrame(w.buf[w.off : w.off+frameBytes])
						w.off += frameBytes
						w.read++
					} else {
						w.previous[0], w.previous[1] = prev0, prev1
						w.next[0], w.next[1] = next0, next1
						if err := w.advance(); err != nil {
							w.phase = phase
							w.left -= i + 1
							return int(i + 1), err
						}
						prev0, prev1 = w.previous[0], w.previous[1]
						next0, next1 = w.next[0], w.next[1]
					}
				}
			}
			diff0, diff1 = next0-prev0, next1-prev1
		}
	}
	w.previous[0], w.previous[1] = prev0, prev1
	w.next[0], w.next[1] = next0, next1
	w.phase = phase
	w.left -= frames
	return int(frames), nil
}

func (w *waveReader) Close() error { return w.closer.Close() }
