package util

import (
	"bytes"
	"compress/zlib"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/aha-hyeong/kumiho/backend/internal/model"
)

const pageManifestVersionByte byte = 1

// FormatVirtualPageID builds a deterministic virtual page ID ("<chapterID>:<pageNumber>").
func FormatVirtualPageID(chapterID string, pageNumber int) string {
	return chapterID + ":" + strconv.Itoa(pageNumber)
}

// ParseVirtualPageID splits a virtual page ID ("<chapterID>:<pageNumber>") back into
// its chapter ID and page number. Returns ok=false for legacy UUID page IDs.
func ParseVirtualPageID(pageID string) (chapterID string, pageNumber int, ok bool) {
	idx := strings.LastIndexByte(pageID, ':')
	if idx <= 0 || idx+1 >= len(pageID) {
		return "", 0, false
	}
	num, err := strconv.Atoi(pageID[idx+1:])
	if err != nil {
		return "", 0, false
	}
	return pageID[:idx], num, true
}

// EncodePageManifest compresses a chapter's page list into a compact zlib BLOB.
// Returns nil if pages is empty.
func EncodePageManifest(pages []model.Page) ([]byte, error) {
	if len(pages) == 0 {
		return nil, nil
	}

	var plain bytes.Buffer
	plain.Grow(len(pages) * 16)
	for _, p := range pages {
		plain.WriteString(strconv.Itoa(p.PageNumber))
		plain.WriteByte('\t')
		// Guard against unexpected control characters in filenames.
		path := strings.ReplaceAll(strings.ReplaceAll(p.Path, "\t", " "), "\n", "")
		plain.WriteString(path)
		if p.Width != 0 || p.Height != 0 {
			plain.WriteByte('\t')
			plain.WriteString(strconv.Itoa(p.Width))
			plain.WriteByte('\t')
			plain.WriteString(strconv.Itoa(p.Height))
		}
		plain.WriteByte('\n')
	}

	var out bytes.Buffer
	out.WriteByte(pageManifestVersionByte)
	zw, err := zlib.NewWriterLevel(&out, zlib.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(plain.Bytes()); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// DecodePageManifest decompresses a chapter's pages_manifest BLOB into model.Page entries
// with deterministic virtual IDs ("<chapterID>:<pageNumber>").
func DecodePageManifest(chapterID string, blob []byte) ([]model.Page, error) {
	if len(blob) == 0 {
		return nil, nil
	}
	if blob[0] != pageManifestVersionByte {
		return nil, errors.New("unsupported page manifest version")
	}

	zr, err := zlib.NewReader(bytes.NewReader(blob[1:]))
	if err != nil {
		return nil, err
	}
	defer func() { _ = zr.Close() }()

	plain, err := io.ReadAll(zr)
	if err != nil {
		return nil, err
	}

	lines := strings.Split(strings.TrimSuffix(string(plain), "\n"), "\n")
	pages := make([]model.Page, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		pageNum, err := strconv.Atoi(parts[0])
		if err != nil {
			continue
		}
		p := model.Page{
			ID:         FormatVirtualPageID(chapterID, pageNum),
			ChapterID:  chapterID,
			PageNumber: pageNum,
			Path:       parts[1],
		}
		if len(parts) >= 4 {
			p.Width, _ = strconv.Atoi(parts[2])
			p.Height, _ = strconv.Atoi(parts[3])
		}
		pages = append(pages, p)
	}
	return pages, nil
}
