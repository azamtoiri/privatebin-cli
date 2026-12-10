package privatebin

import (
	"bytes"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
)

const (
	kdfIterations = 100000
	keySizeBits   = 256
	tagSizeBits   = 128
	pasteKeySize  = 32
	saltSize      = 8
	ivSize        = 16
)

// encrypted is the output of encrypt: the request fields plus the key for the URL.
type encrypted struct {
	adata    json.RawMessage
	ct       string
	pasteKey []byte
}

type pasteData struct {
	Paste string `json:"paste"`
}

// encrypt implements the PrivateBin format v2 paste encryption.
func encrypt(content, password string, formatter Formatter, burn bool, rnd io.Reader) (*encrypted, error) {
	plain, err := json.Marshal(pasteData{Paste: content})
	if err != nil {
		return nil, err
	}
	compressed, err := compress(plain)
	if err != nil {
		return nil, err
	}

	pasteKey := make([]byte, pasteKeySize)
	salt := make([]byte, saltSize)
	iv := make([]byte, ivSize)
	for _, b := range [][]byte{pasteKey, salt, iv} {
		if _, err := io.ReadFull(rnd, b); err != nil {
			return nil, fmt.Errorf("read random bytes: %w", err)
		}
	}

	adata, err := buildAdata(iv, salt, formatter, burn)
	if err != nil {
		return nil, err
	}

	key, err := deriveKey(pasteKey, password, salt)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, iv, compressed, adata)

	return &encrypted{
		adata:    adata,
		ct:       base64.StdEncoding.EncodeToString(ct),
		pasteKey: pasteKey,
	}, nil
}

// buildAdata serializes adata once; the same bytes are used as GCM AAD and in
// the request body, since the server and readers authenticate exactly them.
func buildAdata(iv, salt []byte, formatter Formatter, burn bool) (json.RawMessage, error) {
	burnFlag := 0
	if burn {
		burnFlag = 1
	}
	adata := []any{
		[]any{
			base64.StdEncoding.EncodeToString(iv),
			base64.StdEncoding.EncodeToString(salt),
			kdfIterations, keySizeBits, tagSizeBits,
			"aes", "gcm", "zlib",
		},
		string(formatter),
		0, // open discussion: not supported
		burnFlag,
	}
	b, err := json.Marshal(adata)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func deriveKey(pasteKey []byte, password string, salt []byte) ([]byte, error) {
	passphrase := string(pasteKey) + password
	return pbkdf2.Key(sha256.New, passphrase, salt, kdfIterations, keySizeBits/8)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithNonceSize(block, ivSize)
}

// compress emits raw DEFLATE without a zlib header: although adata says "zlib",
// the reference JS client (and PBinCLI, wbits=-MAX_WBITS) use raw DEFLATE.
func compress(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
