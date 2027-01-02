package speech

import (
	"encoding/binary"
	"math"
	"slices"
)

// wavFile holds mono sound as 16-bit samples.
func wavFile(samples []float32, rate int) []byte {
	size := len(samples) * 2
	le := binary.LittleEndian
	b := make([]byte, 0, 44+size)
	b = le.AppendUint32(append(b, "RIFF"...), uint32(36+size))
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), 1)
	b = le.AppendUint32(le.AppendUint32(b, uint32(rate)), uint32(rate*2))
	b = le.AppendUint16(le.AppendUint16(b, 2), 16)
	b = le.AppendUint32(append(b, "data"...), uint32(size))
	for _, x := range samples {
		b = le.AppendUint16(b, uint16(int16(max(-1, min(1, x))*math.MaxInt16)))
	}
	return b
}

// recordedPCM accepts the browser's PCM format and skips optional RIFF chunks.
func recordedPCM(wav []byte) []byte {
	le := binary.LittleEndian
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || int(le.Uint32(wav[4:])) != len(wav)-8 {
		return nil
	}
	valid := false
	for rest := wav[12:]; len(rest) >= 8; {
		n := int(le.Uint32(rest[4:]))
		if n < 0 || n+n%2 > len(rest)-8 {
			return nil
		}
		data := rest[8 : 8+n]
		switch string(rest[:4]) {
		case "fmt ":
			valid = microphoneFormat(data)
		case "data":
			if valid && n%2 == 0 {
				return data
			}
			return nil
		}
		rest = rest[8+n+n%2:]
	}
	return nil
}

func microphoneFormat(b []byte) bool {
	le := binary.LittleEndian
	return len(b) >= 16 && le.Uint16(b) == 1 && le.Uint16(b[2:]) == 1 && le.Uint32(b[4:]) == 16000 && le.Uint16(b[12:]) == 2 && le.Uint16(b[14:]) == 16
}

const (
	spokenEdge  = 20 // parts of a second left before and after the voice
	spokenPause = 3  // parts of a second between two sentences, as long as the model rests within a text
)

// trimmed takes away the half second of silence the model puts on each side, and leaves the pause after a sentence.
func trimmed(samples []float32, rate int) []float32 {
	peak := float32(0)
	for _, x := range samples {
		peak = max(peak, x, -x)
	}
	quiet := func(x float32) bool { return max(x, -x) <= peak/50 }
	from, to := 0, len(samples)
	for from < to && quiet(samples[from]) {
		from++
	}
	for to > from && quiet(samples[to-1]) {
		to--
	}
	voice := samples[max(0, from-rate/spokenEdge):min(len(samples), to+rate/spokenEdge)]
	return append(slices.Clone(voice), make([]float32, rate/spokenPause)...)
}

// halved leaves every second sample, without the tones that fewer samples cannot hold.
func halved(samples []float32) []float32 {
	const reach = 31 // samples on each side that take part
	var weights [2*reach + 1]float64
	sum := 0.0
	for i := range weights {
		x := float64(i-reach) * .46 // where the tones end, as a part of the old samples
		w := .54 + .46*math.Cos(math.Pi*float64(i-reach)/(reach+1))
		if x != 0 {
			w *= math.Sin(math.Pi*x) / (math.Pi * x)
		}
		weights[i] = w
		sum += w
	}
	half := make([]float32, len(samples)/2)
	for i := range half {
		total := 0.0
		for j, w := range weights {
			if at := 2*i + j - reach; at >= 0 && at < len(samples) {
				total += w * float64(samples[at])
			}
		}
		half[i] = float32(total / sum)
	}
	return half
}
