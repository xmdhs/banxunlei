package btn

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"strings"
)

// TorrentIdentifier computes the BTN-Spec irreversible torrent identifier:
// 1. lowercase infoHash
// 2. crc32(infoHash) rendered as little-endian hex (matching Guava Hashing.crc32().toString() byte order)
//    Note: BTN-Spec example input "a5b24a285c3533d80ce62181813640ac4a0e6ed7" produces
//    salt "4063bf66" and sha256 "52fa13494a4571a951b46b1a04be19ab9d8089c3d3761956c99f5435e6f2c8ad".
// 3. sha256(infoHash + salt) as lowercase hex.
func TorrentIdentifier(infoHash string) string {
	normalized := strings.ToLower(strings.TrimSpace(infoHash))
	sum := crc32.ChecksumIEEE([]byte(normalized))
	var le [4]byte
	binary.LittleEndian.PutUint32(le[:], sum)
	salt := hex.EncodeToString(le[:])
	digest := sha256.Sum256([]byte(normalized + salt))
	return hex.EncodeToString(digest[:])
}

// AnonymizeDownloader hashes a downloader URL with a persistent salt.
func AnonymizeDownloader(rootURL, salt string) string {
	digest := sha256.Sum256([]byte(strings.TrimSpace(rootURL) + ":" + salt))
	return hex.EncodeToString(digest[:])
}
