// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"encoding/binary"
	"math"
	"math/rand"
	"testing"

	"cdr2affinity/scene"
)

func buildTransparency(kind, mode uint32, start, end float64, fill uint32) []byte {
	b := make([]byte, 125)
	binary.LittleEndian.PutUint32(b, 0x514)
	binary.LittleEndian.PutUint32(b[4:], 117)
	b[8] = 5
	binary.LittleEndian.PutUint32(b[8+tpType:], kind)
	binary.LittleEndian.PutUint64(b[8+tpStart:], math.Float64bits(start))
	binary.LittleEndian.PutUint64(b[8+tpEnd:], math.Float64bits(end))
	binary.LittleEndian.PutUint32(b[8+tpMode:], mode)
	binary.LittleEndian.PutUint32(b[8+tpTarget:], 2)
	binary.LittleEndian.PutUint32(b[8+tpFill:], fill)
	return b
}

func TestTransparency(t *testing.T) {
	got := decodeTransparency(buildTransparency(0, 9, 0, 0, 0), nil)
	if got != (transparency{Opacity: 1, Blend: "Multiply"}) {
		t.Errorf("multiply: %+v", got)
	}
	got = decodeTransparency(buildTransparency(0, 0, 40, 0, 0), nil)
	if math.Abs(got.Opacity-.6) > 1e-9 || got.Blend != "" || got.Note == "" {
		t.Errorf("uniform: %+v", got)
	}
	got = decodeTransparency(buildTransparency(0, 7, 0, 0, 0), nil)
	if got.Blend != "" || got.Note == "" {
		t.Errorf("add: %+v", got)
	}
	got = decodeTransparency(buildTransparency(1, 0, 0, 50, 0), nil)
	if got.Opacity != .75 || got.Gradient != nil || got.Note == "" {
		t.Errorf("gradient without fill: %+v", got)
	}
	grey := &scene.Fill{Kind: scene.Linear, Stops: []scene.Stop{
		{Color: scene.Color{Kind: scene.CMYK, V: [4]float64{0, 0, 0, 1}}, Opacity: 1},
		{Offset: 1, Color: scene.Color{Kind: scene.Gray, V: [4]float64{1}}, Opacity: 1}}}
	got = decodeTransparency(buildTransparency(1, 0, 0, 0, 3), func(id uint32) *scene.Fill {
		if id != 3 {
			t.Errorf("fill %d", id)
		}
		return grey
	})
	if got.Gradient == nil || got.Gradient.Stops[0].Opacity != 0 || got.Gradient.Stops[1].Opacity != 1 || grey.Stops[0].Opacity != 1 {
		t.Errorf("gradient: %+v", got)
	}
	lens := buildTransparency(0, 0, 0, 0, 0)
	lens[8] = 1
	if got = decodeTransparency(lens, nil); got.Opacity != 1 || got.Note == "" {
		t.Errorf("lens: %+v", got)
	}
}

func TestCollectEffects(t *testing.T) {
	flag := []byte{1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0}
	if e := collectEffects(map[uint32][]byte{0x4ae2: flag, 0x36b1: {1, 0, 0, 0}, 0x1e: nil}); e != (effects{}) {
		t.Errorf("plain object: %+v", e)
	}
	if e := collectEffects(map[uint32][]byte{0x1f45: {9, 0, 0, 0}}); !e.ClipContainer || e.ClipID != 9 {
		t.Errorf("clip: %+v", e)
	}
	if e := collectEffects(map[uint32][]byte{0x1f45: {0x14, 5, 0, 0, 4, 0, 0, 0, 9, 0, 0, 0}}); e.ClipID != 9 {
		t.Errorf("clip with header: %+v", e)
	}
	if e := collectEffects(map[uint32][]byte{0x1f45: {1}, 0x7777: nil}); e.ClipContainer || e.Note == "" {
		t.Errorf("damaged: %+v", e)
	}
}

func TestObjectNotes(t *testing.T) {
	if skip, note := objectNote(3); skip || note != "" {
		t.Error("curve")
	}
	if skip, note := objectNote(31); !skip || note != "" {
		t.Error("token")
	}
	if skip, note := objectNote(10); !skip || note == "" {
		t.Error("OLE")
	}
	if skip, note := objectNote(999); !skip || note == "" {
		t.Error("unknown")
	}
	if chunkNote("loda") != "" || chunkNote("lnkg") == "" {
		t.Error("chunk notes")
	}
}

func TestEffectsDamaged(t *testing.T) {
	good := buildTransparency(1, 9, 10, 20, 1)
	try := func(b []byte) {
		o := decodeTransparency(b, func(uint32) *scene.Fill { return nil }).Opacity
		if !(o >= 0 && o <= 1) {
			t.Fatalf("opacity %v", o)
		}
		collectEffects(map[uint32][]byte{0x1f45: b, 0x32c9: b, 0x4ace: b})
	}
	rnd := rand.New(rand.NewSource(2))
	for n := range good {
		try(good[:n])
	}
	for range 20000 {
		b := append([]byte(nil), good...)
		b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
		b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
		try(b)
	}
	try(nil)
}
