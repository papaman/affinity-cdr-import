// This Source Code Form is subject to the terms of the Mozilla Public License, v. 2.0.
// If a copy of the MPL was not distributed with this file, You can obtain one at
// https://mozilla.org/MPL/2.0/. Parts of the file format logic are derived from libcdr.

package cdr

import (
	"math/rand"
	"testing"
)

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
	good := transparencyArg(1, 9, targetBoth, 10, 20, 1)
	greys := map[uint32]*fillStyle{1: {typ: 2, grad: gradient{stops: []gradStop{{c: gray(0)}, {off: 1, c: gray(1)}}}}}
	try := func(b []byte) {
		o := decodeTransparency(b, nil, greys, nil).Opacity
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
