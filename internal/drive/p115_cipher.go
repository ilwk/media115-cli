package drive

// 115's App API download payload format. Adapted from OpenStrm's crypto.ts
// (MIT, Copyright 2025 OpenStrm); see third-party/OpenStrm-MIT.txt.
// This only encodes/decodes the service's payload; Cookie auth is still required.

import (
	"bytes"
	"encoding/base64"
	"errors"
	"math/big"
	"slices"
)

var download115Modulus, _ = new(big.Int).SetString("8686980c0f5a24c4b9d43020cd2c22703ff3f450756529058b1cf88f09b8602136477198a6e2683149659bd122c33592fdb5ad47944ad1ea4d36c6b172aad6338c3bb6ac6227502d010993ac967d1aef00f0c8e038de2e4d3bc2ec368af2e9f10a6f1eda4f7262f136420c07c331b871bf139f74f3010e3c4fe57df3afb71683", 16)
var download115Exponent = big.NewInt(65537)
var download115Seed = []byte{
	0xf0, 0xe5, 0x69, 0xae, 0xbf, 0xdc, 0xbf, 0x8a,
	0x1a, 0x45, 0xe8, 0xbe, 0x7d, 0xa6, 0x73, 0xb8,
	0xde, 0x8f, 0xe7, 0xc4, 0x45, 0xda, 0x86, 0xc4,
	0x9b, 0x64, 0x8b, 0x14, 0x6a, 0xb4, 0xf1, 0xaa,
	0x38, 0x01, 0x35, 0x9e, 0x26, 0x69, 0x2c, 0x86,
	0x00, 0x6b, 0x4f, 0xa5, 0x36, 0x34, 0x62, 0xa6,
	0x2a, 0x96, 0x68, 0x18, 0xf2, 0x4a, 0xfd, 0xbd,
	0x6b, 0x97, 0x8f, 0x4d, 0x8f, 0x89, 0x13, 0xb7,
	0x6c, 0x8e, 0x93, 0xed, 0x0e, 0x0d, 0x48, 0x3e,
	0xd7, 0x2f, 0x88, 0xd8, 0xfe, 0xfe, 0x7e, 0x86,
	0x50, 0x95, 0x4f, 0xd1, 0xeb, 0x83, 0x26, 0x34,
	0xdb, 0x66, 0x7b, 0x9c, 0x7e, 0x9d, 0x7a, 0x81,
	0x32, 0xea, 0xb6, 0x33, 0xde, 0x3a, 0xa9, 0x59,
	0x34, 0x66, 0x3b, 0xaa, 0xba, 0x81, 0x60, 0x48,
	0xb9, 0xd5, 0x81, 0x9c, 0xf8, 0x6c, 0x84, 0x77,
	0xff, 0x54, 0x78, 0x26, 0x5f, 0xbe, 0xe8, 0x1e,
	0x36, 0x9f, 0x34, 0x80, 0x5c, 0x45, 0x2c, 0x9b,
	0x76, 0xd5, 0x1b, 0x8f, 0xcc, 0xc3, 0xb8, 0xf5,
}
var download115KeyLong = []byte{0x78, 0x06, 0xad, 0x4c, 0x33, 0x86, 0x5d, 0x18, 0x4c, 0x01, 0x3f, 0x46}

func download115Key(seed []byte, n int) []byte {
	key := make([]byte, n)
	for i := range key {
		key[i] = (seed[i] + download115Seed[n*i]) ^ download115Seed[n*(n-i-1)]
	}
	return key
}
func download115XOR(src, key []byte) []byte {
	out := make([]byte, len(src))
	head := len(src) % 4
	for i := range src {
		if i < head {
			out[i] = src[i] ^ key[i]
		} else {
			out[i] = src[i] ^ key[(i-head)%len(key)]
		}
	}
	return out
}
func encodeDownload115(input []byte) string {
	seed := make([]byte, 16)
	data := download115XOR(input, download115Key(seed, 4))
	slices.Reverse(data)
	payload := append(seed, download115XOR(data, download115KeyLong)...)
	var cipher []byte
	for len(payload) > 0 {
		n := min(117, len(payload))
		block := make([]byte, 128)
		for i := 1; i < 127-n; i++ {
			block[i] = 2
		}
		copy(block[128-n:], payload[:n])
		v := new(big.Int).SetBytes(block)
		cipher = append(cipher, v.Exp(v, download115Exponent, download115Modulus).FillBytes(make([]byte, 128))...)
		payload = payload[n:]
	}
	return base64.StdEncoding.EncodeToString(cipher)
}
func decodeDownload115(encoded string, requestSeed []byte) ([]byte, error) {
	cipher, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(cipher) == 0 || len(cipher)%128 != 0 || len(requestSeed) != 16 {
		return nil, errors.New("invalid 115 encrypted playback response")
	}
	var plain []byte
	for len(cipher) > 0 {
		v := new(big.Int).SetBytes(cipher[:128])
		if v.Cmp(download115Modulus) >= 0 {
			return nil, errors.New("invalid 115 playback block")
		}
		block := v.Exp(v, download115Exponent, download115Modulus).FillBytes(make([]byte, 128))
		block = bytes.TrimLeft(block, "\x00")
		if len(block) < 10 || (block[0] != 1 && block[0] != 2) {
			return nil, errors.New("invalid 115 playback padding")
		}
		sep := bytes.IndexByte(block[1:], 0) + 1
		if sep < 9 || sep >= len(block)-1 {
			return nil, errors.New("invalid 115 playback delimiter")
		}
		plain = append(plain, block[sep+1:]...)
		cipher = cipher[128:]
	}
	if len(plain) <= 16 {
		return nil, errors.New("invalid 115 playback payload")
	}
	data := download115XOR(plain[16:], download115Key(plain[:16], 12))
	slices.Reverse(data)
	return download115XOR(data, download115Key(requestSeed, 4)), nil
}
