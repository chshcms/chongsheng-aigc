package ai

import (
	"encoding/binary"
	"strings"
)

// mediaDurationSeconds 解析音频字节的时长（秒），支持 MP3 与 WAV；无法解析时返回 0。
// 数字人上游按音频时长计费，提交前必须给出时长，否则上游会尝试自行探测媒体而失败。
func mediaDurationSeconds(data []byte, mime string) float64 {
	if len(data) == 0 {
		return 0
	}
	m := strings.ToLower(mime)
	if strings.Contains(m, "wav") || isWAV(data) {
		if d := wavDuration(data); d > 0 {
			return d
		}
	}
	return mp3Duration(data)
}

func isWAV(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

func wavDuration(data []byte) float64 {
	byteRate := 0
	offset := 12
	for offset+8 <= len(data) {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		body := offset + 8
		switch id {
		case "fmt ":
			if body+16 <= len(data) {
				byteRate = int(binary.LittleEndian.Uint32(data[body+8 : body+12]))
			}
		case "data":
			if byteRate > 0 {
				if size > 0 && body+size <= len(data) {
					return float64(size) / float64(byteRate)
				}
				return float64(len(data)-body) / float64(byteRate)
			}
		}
		if size < 0 {
			break
		}
		offset = body + size
		if size%2 == 1 {
			offset++
		}
	}
	return 0
}

var (
	mp3BitrateV1L3 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mp3BitrateV2L3 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
)

// mp3Duration 解析 MPEG Layer III 时长：Xing/Info 头按帧数计算，否则按首帧码率估算。
func mp3Duration(data []byte) float64 {
	off := 0
	if len(data) >= 10 && string(data[0:3]) == "ID3" {
		size := int(data[6])<<21 | int(data[7])<<14 | int(data[8])<<7 | int(data[9])
		off = 10 + size
		if data[5]&0x10 != 0 {
			off += 10
		}
	}
	for off+4 <= len(data) {
		if data[off] == 0xFF && data[off+1]&0xE0 == 0xE0 {
			break
		}
		off++
	}
	if off+4 > len(data) {
		return 0
	}
	b1, b2, b3 := data[off+1], data[off+2], data[off+3]
	version := (b1 >> 3) & 0x03 // 3: MPEG1, 2: MPEG2, 0: MPEG2.5
	layer := (b1 >> 1) & 0x03   // 1: Layer III
	if version == 1 || layer != 1 {
		return 0
	}
	bitrateIdx := int(b2 >> 4)
	sampleIdx := int((b2 >> 2) & 0x03)
	if bitrateIdx == 0 || bitrateIdx == 15 || sampleIdx == 3 {
		return 0
	}
	bitrate := mp3BitrateV2L3[bitrateIdx]
	sampleRates := [3]int{22050, 24000, 16000}
	coef := 72
	samplesPerFrame := 576
	if version == 3 {
		bitrate = mp3BitrateV1L3[bitrateIdx]
		sampleRates = [3]int{44100, 48000, 32000}
		coef = 144
		samplesPerFrame = 1152
	}
	sampleRate := sampleRates[sampleIdx]
	if bitrate <= 0 || sampleRate <= 0 {
		return 0
	}
	padding := int((b2 >> 1) & 0x01)
	frameLen := coef*bitrate*1000/sampleRate + padding

	// Xing/Info 头位于帧头 + 4 + side info 之后。
	mono := (b3>>6)&0x03 == 3
	sideInfo := 32
	if version == 3 {
		if mono {
			sideInfo = 17
		}
	} else if mono {
		sideInfo = 9
	} else {
		sideInfo = 17
	}
	xing := off + 4 + sideInfo
	if xing+12 <= len(data) {
		tag := string(data[xing : xing+4])
		if tag == "Xing" || tag == "Info" {
			flags := binary.BigEndian.Uint32(data[xing+4 : xing+8])
			if flags&0x01 != 0 {
				frames := int(binary.BigEndian.Uint32(data[xing+8 : xing+12]))
				if frames > 0 {
					return float64(frames*samplesPerFrame) / float64(sampleRate)
				}
			}
		}
	}
	if frameLen <= 0 {
		return 0
	}
	end := len(data)
	if end >= 128 && string(data[end-128:end-125]) == "TAG" {
		end -= 128
	}
	total := end - off
	if total <= 0 {
		return 0
	}
	return float64(total*8) / float64(bitrate*1000)
}
