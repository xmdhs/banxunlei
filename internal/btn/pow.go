package btn

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
)

// SolvePoW solves a BTN Proof-of-Work challenge concurrently across available CPU cores.
// It searches for an 8-byte big-endian nonce such that SHA-256(challenge || nonce)
// has at least difficultyBits leading zero bits.
func SolvePoW(ctx context.Context, challenge []byte, difficultyBits int, algorithm string) ([]byte, error) {
	if algorithm != "" && !strings.EqualFold(algorithm, "SHA-256") {
		return nil, fmt.Errorf("unsupported PoW algorithm: %s", algorithm)
	}
	if difficultyBits < 0 || difficultyBits > 256 {
		return nil, fmt.Errorf("invalid difficultyBits: %d", difficultyBits)
	}

	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}

	var found atomic.Bool
	resultCh := make(chan []byte, 1)

	var seedBuf [8]byte
	_, _ = rand.Read(seedBuf[:])
	baseNonce := binary.BigEndian.Uint64(seedBuf[:])

	for w := 0; w < workers; w++ {
		go func(workerID uint64) {
			h := sha256.New()
			var nonceBuf [8]byte
			var digest [sha256.Size]byte
			nonce := baseNonce + workerID
			step := uint64(workers)

			for !found.Load() {
				if ctx.Err() != nil {
					return
				}
				h.Reset()
				_, _ = h.Write(challenge)
				binary.BigEndian.PutUint64(nonceBuf[:], nonce)
				_, _ = h.Write(nonceBuf[:])
				h.Sum(digest[:0])

				if HasLeadingZeroBits(digest[:], difficultyBits) {
					if found.CompareAndSwap(false, true) {
						out := make([]byte, 8)
						copy(out, nonceBuf[:])
						resultCh <- out
					}
					return
				}
				nonce += step
			}
		}(uint64(w))
	}

	select {
	case res := <-resultCh:
		return res, nil
	case <-ctx.Done():
		found.Store(true)
		return nil, ctx.Err()
	}
}

func HasLeadingZeroBits(hash []byte, bits int) bool {
	fullBytes := bits / 8
	remBits := bits % 8
	if fullBytes > len(hash) || (fullBytes == len(hash) && remBits > 0) {
		return false
	}
	for i := 0; i < fullBytes; i++ {
		if hash[i] != 0 {
			return false
		}
	}
	if remBits > 0 {
		mask := byte(0xFF << (8 - remBits))
		return (hash[fullBytes] & mask) == 0
	}
	return true
}
