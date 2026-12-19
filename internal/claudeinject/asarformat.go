package claudeinject

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// ASAR is Electron's archive format. Its on-disk layout (matching what
// Electron's @electron/asar writes and what Code Sandbox patches in place):
//
//	offset 0:  uint32 = 4            (pickle payload-size field, fixed)
//	offset 4:  uint32 = header length (JSON length padded to 4-byte alignment)
//	offset 8:  uint32 = header length (JSON length padded to 4-byte alignment)
//	offset 12: uint32 = header JSON length (unpadded)
//	offset 16: header JSON (headerJSONLen bytes)
//	...        zero padding to (8 + headerPaddedLen)
//	offset 8+headerPaddedLen: file data, each file's offset relative here
//
// Every file entry carries an optional integrity block (algorithm SHA256,
// blockSize 4MiB, and one hash per block) that Electron verifies at load when
// the asarIntegrity fuse is enabled.

const (
	// asarBlockSize is the integrity block size Electron uses (4 MiB).
	asarBlockSize = 4194304
	// asarHeaderPrelude is the fixed pickle header before the JSON: 4 bytes
	// (fixed size) + 4 bytes (padded length) + 4 bytes (padded length) + 4
	// bytes (unpadded JSON length).
	asarHeaderPrelude = 16
)

// asarHeader is the decoded JSON header of an ASAR archive.
type asarHeader struct {
	Files map[string]*asarNode `json:"files"`
}

// asarNode is one file or directory in the ASAR tree. Files carry size/offset
// and (optionally) an integrity block; directories carry a nested Files map.
type asarNode struct {
	Size      int64            `json:"size,omitempty"`
	Offset    string           `json:"offset,omitempty"`
	Unpacked  bool             `json:"unpacked,omitempty"`
	Integrity *asarIntegrity   `json:"integrity,omitempty"`
	Files     map[string]*asarNode `json:"files,omitempty"`
}

// asarIntegrity is the per-file integrity block Electron verifies.
type asarIntegrity struct {
	Algorithm string   `json:"algorithm"`
	Hash      string   `json:"hash"`
	BlockSize int      `json:"blockSize"`
	Blocks    []string `json:"blocks"`
}

// asarFile is a flattened, injectable view of one file inside the archive.
type asarFile struct {
	// Path is the slash-separated path relative to the archive root.
	Path string
	// Node is the (mutable) node in the header tree.
	Node *asarNode
	// Data is the file's current byte content.
	Data []byte
}

// parseASAR decodes an ASAR archive, returning the header tree, the data-start
// offset, and the raw bytes.
//
// On-disk layout (Electron's @electron/asar pickle framing):
//
//	offset 0:  uint32 = 4                       (fixed pickle size)
//	offset 4:  uint32 = 8 + pad4(jsonLen)       (pickle payload size, u1)
//	offset 8:  uint32 = u1 - 4                  (u2)
//	offset 12: uint32 = jsonLen                 (unpadded JSON length, u3)
//	offset 16: header JSON (jsonLen bytes), then zero padding to 4-alignment
//	offset 8+u1: file data (each file's offset is relative here)
func parseASAR(b []byte) (*asarHeader, int, error) {
	if len(b) < asarHeaderPrelude {
		return nil, 0, fmt.Errorf("asar too short (%d bytes)", len(b))
	}
	paddedPayload := binary.LittleEndian.Uint32(b[4:8])
	jsonLen := binary.LittleEndian.Uint32(b[12:16])
	if int(asarHeaderPrelude+jsonLen) > len(b) {
		return nil, 0, fmt.Errorf("asar header length %d exceeds file size %d", jsonLen, len(b))
	}
	var header asarHeader
	if err := json.Unmarshal(b[asarHeaderPrelude:asarHeaderPrelude+jsonLen], &header); err != nil {
		return nil, 0, fmt.Errorf("parse asar header: %w", err)
	}
	dataStart := int(8 + paddedPayload)
	if dataStart > len(b) {
		return nil, 0, fmt.Errorf("asar data start %d exceeds file size %d", dataStart, len(b))
	}
	return &header, dataStart, nil
}

// readASARFile extracts one file's bytes given the data-start offset.
func readASARFile(b []byte, dataStart int, node *asarNode) ([]byte, error) {
	if node == nil {
		return nil, fmt.Errorf("asar node is nil")
	}
	if node.Unpacked {
		return nil, fmt.Errorf("file is unpacked; content lives outside the archive")
	}
	var off int64
	if _, err := fmt.Sscanf(node.Offset, "%d", &off); err != nil {
		return nil, fmt.Errorf("parse offset %q: %w", node.Offset, err)
	}
	start := dataStart + int(off)
	end := start + int(node.Size)
	if start < dataStart || end > len(b) {
		return nil, fmt.Errorf("file range [%d,%d) out of bounds (len %d)", start, end, len(b))
	}
	return b[start:end], nil
}

// walkASAR flattens the header tree into a slice of file entries (directories
// are skipped). Unpacked nodes (unpacked:true, content lives in app.asar.unpacked)
// are returned with nil Data and their original offset preserved so the rebuild
// keeps them intact. The result is sorted by path for determinism.
func walkASAR(header *asarHeader, data []byte, dataStart int) ([]*asarFile, error) {
	var files []*asarFile
	var walk func(prefix string, node *asarNode) error
	walk = func(prefix string, node *asarNode) error {
		if node.Files != nil {
			keys := make([]string, 0, len(node.Files))
			for k := range node.Files {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				child := node.Files[k]
				path := k
				if prefix != "" {
					path = prefix + "/" + k
				}
				if err := walk(path, child); err != nil {
					return err
				}
			}
			return nil
		}
		if node.Unpacked {
			// Unpacked files carry no inline content; preserve their entry as-is.
			files = append(files, &asarFile{Path: prefix, Node: node, Data: nil})
			return nil
		}
		content, err := readASARFile(data, dataStart, node)
		if err != nil {
			return fmt.Errorf("read %s: %w", prefix, err)
		}
		files = append(files, &asarFile{Path: prefix, Node: node, Data: content})
		return nil
	}
	if err := walk("", &asarNode{Files: header.Files}); err != nil {
		return nil, err
	}
	return files, nil
}

// integrityFor computes the Electron integrity block for a byte slice.
func integrityFor(data []byte) *asarIntegrity {
	h := sha256.Sum256(data)
	integ := &asarIntegrity{
		Algorithm: "SHA256",
		Hash:      hex.EncodeToString(h[:]),
		BlockSize: asarBlockSize,
	}
	for start := 0; start < len(data); start += asarBlockSize {
		end := start + asarBlockSize
		if end > len(data) {
			end = len(data)
		}
		bh := sha256.Sum256(data[start:end])
		integ.Blocks = append(integ.Blocks, hex.EncodeToString(bh[:]))
	}
	return integ
}

// headerJSONSHA256 returns the hex SHA-256 digest of the header JSON of an ASAR
// archive. Electron's "embedded ASAR integrity validation" (the
// EnableEmbeddedAsarIntegrityValidation fuse) verifies this digest against the
// value baked into the host executable's "ElectronAsar" resource, so a patched
// archive must have its new header digest written back into the executable.
func headerJSONSHA256(b []byte) (string, error) {
	_, _, jsonLen, err := asarPrelude(b)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b[asarHeaderPrelude : asarHeaderPrelude+jsonLen])
	return hex.EncodeToString(sum[:]), nil
}

// asarPrelude decodes the pickle prelude of an ASAR archive and returns the
// padded payload size (u1) and the unpadded header JSON length (u3).
func asarPrelude(b []byte) (uint32, uint32, int, error) {
	if len(b) < asarHeaderPrelude {
		return 0, 0, 0, fmt.Errorf("asar too short (%d bytes)", len(b))
	}
	u1 := binary.LittleEndian.Uint32(b[4:8])
	jsonLen := binary.LittleEndian.Uint32(b[12:16])
	if int(asarHeaderPrelude+jsonLen) > len(b) {
		return 0, 0, 0, fmt.Errorf("asar header length %d exceeds file size %d", jsonLen, len(b))
	}
	return u1, u1 - 4, int(jsonLen), nil
}

// buildASAR serializes the header tree and file contents into a fresh archive.
// Every file is written in sorted path order and assigned sequential offsets;
// integrity blocks are (re)computed so Electron's integrity check passes after
// any content mutation. The header framing mirrors @electron/asar: an 8-byte
// pickle size, two payload-size words, the JSON length, then the JSON padded to
// 4-byte alignment; file data follows at offset 8+u1.
func buildASAR(header *asarHeader, files []*asarFile) ([]byte, error) {
	// Assign offsets and re-compute integrity for every packed file in path
	// order. Unpacked files (Data == nil) keep their original offset/size and
	// integrity untouched: their content lives in app.asar.unpacked, not here.
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var dataBuf []byte
	for _, f := range files {
		if f.Node.Unpacked || f.Data == nil {
			continue
		}
		f.Node.Offset = fmt.Sprintf("%d", len(dataBuf))
		f.Node.Size = int64(len(f.Data))
		if f.Node.Integrity != nil {
			f.Node.Integrity = integrityFor(f.Data)
		}
		f.Node.Unpacked = false
		dataBuf = append(dataBuf, f.Data...)
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("marshal asar header: %w", err)
	}
	jsonLen := len(headerJSON)
	jsonLenPadded := (jsonLen + 3) &^ 3
	// u1 (offset 4) is the pickle payload size: 8 + padded JSON length, so the
	// data section begins at offset 8 + u1.
	u1 := uint32(8 + jsonLenPadded)
	u2 := u1 - 4
	u3 := uint32(jsonLen)

	out := make([]byte, 0, int(u1)+len(dataBuf))
	var prelude [asarHeaderPrelude]byte
	binary.LittleEndian.PutUint32(prelude[0:4], 4)
	binary.LittleEndian.PutUint32(prelude[4:8], u1)
	binary.LittleEndian.PutUint32(prelude[8:12], u2)
	binary.LittleEndian.PutUint32(prelude[12:16], u3)
	out = append(out, prelude[:]...)
	out = append(out, headerJSON...)
	for i := jsonLen; i < jsonLenPadded; i++ {
		out = append(out, 0)
	}
	out = append(out, dataBuf...)
	return out, nil
}
