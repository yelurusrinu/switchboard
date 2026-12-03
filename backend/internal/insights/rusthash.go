package insights

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

/**
 * jcode names a project's memory store after the directory:
 *
 *	let mut hasher = DefaultHasher::new();
 *	project_dir.hash(&mut hasher);
 *	format!("{:016x}", hasher.finish())
 *
 * (crates/jcode-base/src/memory.rs). DefaultHasher is SipHash-1-3 with zero
 * keys, and Path's Hash writes each component's bytes, skipping separators and
 * `.` components, then the total number of bytes written. Reproducing it lets
 * the Library name every store's folder exactly, instead of guessing from what
 * the memories happen to mention.
 *
 * Rust documents DefaultHasher's algorithm as unspecified, so a mismatch is
 * possible in some future toolchain. The test pins it to values produced by
 * real rustc, and callers fall back to the event-log attribution when no
 * candidate folder hashes to a file.
 */
func rustPathHash(path string) string {
	b := []byte(path)
	var buf []byte
	var chunkBits uint64
	add := func(part []byte) {
		chunkBits = bits.RotateLeft64(chunkBits+uint64(len(part)), -2)
		buf = append(buf, part...)
	}
	start := 0
	for i := 0; i < len(b); i++ {
		if b[i] != '/' {
			continue
		}
		if i > start {
			add(b[start:i])
		}
		start = i + 1
		tail := b[start:]
		if (len(tail) == 1 && tail[0] == '.') || (len(tail) > 1 && tail[0] == '.' && tail[1] == '/') {
			start++
		}
	}
	if start < len(b) {
		add(b[start:])
	}
	var usize [8]byte
	binary.LittleEndian.PutUint64(usize[:], chunkBits)
	buf = append(buf, usize[:]...)
	return fmt.Sprintf("%016x", sip13(buf))
}

func sip13(data []byte) uint64 {
	v0 := uint64(0x736f6d6570736575)
	v1 := uint64(0x646f72616e646f6d)
	v2 := uint64(0x6c7967656e657261)
	v3 := uint64(0x7465646279746573)
	round := func() {
		v0 += v1
		v1 = bits.RotateLeft64(v1, 13)
		v1 ^= v0
		v0 = bits.RotateLeft64(v0, 32)
		v2 += v3
		v3 = bits.RotateLeft64(v3, 16)
		v3 ^= v2
		v0 += v3
		v3 = bits.RotateLeft64(v3, 21)
		v3 ^= v0
		v2 += v1
		v1 = bits.RotateLeft64(v1, 17)
		v1 ^= v2
		v2 = bits.RotateLeft64(v2, 32)
	}
	n := len(data)
	i := 0
	for ; i+8 <= n; i += 8 {
		m := binary.LittleEndian.Uint64(data[i:])
		v3 ^= m
		round()
		v0 ^= m
	}
	last := uint64(n&0xff) << 56
	for j := 0; i+j < n; j++ {
		last |= uint64(data[i+j]) << (8 * j)
	}
	v3 ^= last
	round()
	v0 ^= last
	v2 ^= 0xff
	round()
	round()
	round()
	return v0 ^ v1 ^ v2 ^ v3
}
