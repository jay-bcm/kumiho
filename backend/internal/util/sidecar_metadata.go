package util

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const SettingMetadataSidecarWriteback = "metadata_sidecar_writeback"

// SidecarMetadata represents normalized metadata read from or written to
// cross-viewer compatible sidecar files (ComicInfo.xml, series.json).
type SidecarMetadata struct {
	Title           string
	OriginalTitle   string
	Description     string
	Authors         string
	Publisher       string
	PublicationYear string
	PublishedAt     string
	ISBN            string
	Tags            string
	Status          string
}

// IsEmpty reports whether all metadata fields are blank.
func (m *SidecarMetadata) IsEmpty() bool {
	if m == nil {
		return true
	}
	return strings.TrimSpace(m.Title) == "" &&
		strings.TrimSpace(m.OriginalTitle) == "" &&
		strings.TrimSpace(m.Description) == "" &&
		strings.TrimSpace(m.Authors) == "" &&
		strings.TrimSpace(m.Publisher) == "" &&
		strings.TrimSpace(m.PublicationYear) == "" &&
		strings.TrimSpace(m.PublishedAt) == "" &&
		strings.TrimSpace(m.ISBN) == "" &&
		strings.TrimSpace(m.Tags) == "" &&
		strings.TrimSpace(m.Status) == ""
}

// MergeMissing copies non-empty fields from fallback into empty fields of m.
func (m *SidecarMetadata) MergeMissing(fallback *SidecarMetadata) {
	if m == nil || fallback == nil {
		return
	}
	fillIfEmpty := func(dst *string, src string) {
		if strings.TrimSpace(*dst) == "" && strings.TrimSpace(src) != "" {
			*dst = strings.TrimSpace(src)
		}
	}
	fillIfEmpty(&m.Title, fallback.Title)
	fillIfEmpty(&m.OriginalTitle, fallback.OriginalTitle)
	fillIfEmpty(&m.Description, fallback.Description)
	fillIfEmpty(&m.Authors, fallback.Authors)
	fillIfEmpty(&m.Publisher, fallback.Publisher)
	fillIfEmpty(&m.PublicationYear, fallback.PublicationYear)
	fillIfEmpty(&m.PublishedAt, fallback.PublishedAt)
	fillIfEmpty(&m.ISBN, fallback.ISBN)
	fillIfEmpty(&m.Tags, fallback.Tags)
	fillIfEmpty(&m.Status, fallback.Status)
}

type comicInfoXML struct {
	XMLName                   xml.Name `xml:"ComicInfo"`
	XmlnsXsd                  string   `xml:"xmlns:xsd,attr,omitempty"`
	XmlnsXsi                  string   `xml:"xmlns:xsi,attr,omitempty"`
	Title                     string   `xml:"Title,omitempty"`
	Series                    string   `xml:"Series,omitempty"`
	LocalizedSeries           string   `xml:"LocalizedSeries,omitempty"`
	Summary                   string   `xml:"Summary,omitempty"`
	Writer                    string   `xml:"Writer,omitempty"`
	Penciller                 string   `xml:"Penciller,omitempty"`
	Inker                     string   `xml:"Inker,omitempty"`
	Publisher                 string   `xml:"Publisher,omitempty"`
	Year                      string   `xml:"Year,omitempty"`
	Month                     string   `xml:"Month,omitempty"`
	Day                       string   `xml:"Day,omitempty"`
	Genre                     string   `xml:"Genre,omitempty"`
	Tags                      string   `xml:"Tags,omitempty"`
	GTIN                      string   `xml:"GTIN,omitempty"`
	PublishingStatusTachiyomi string   `xml:"PublishingStatusTachiyomi,omitempty"`
}

var sidecarYearRe = regexp.MustCompile(`\b(19|20)\d{2}\b`)

// ParseComicInfoXML parses a ComicRack/Komga/Kavita compatible ComicInfo.xml payload.
func ParseComicInfoXML(data []byte) (*SidecarMetadata, error) {
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var ci comicInfoXML
	if err := xml.Unmarshal(trimmed, &ci); err != nil {
		return nil, err
	}

	meta := &SidecarMetadata{
		Title:         strings.TrimSpace(ci.Series),
		OriginalTitle: strings.TrimSpace(ci.LocalizedSeries),
		Description:   strings.TrimSpace(ci.Summary),
		Authors:       joinUniqueCSV(ci.Writer, ci.Penciller, ci.Inker),
		Publisher:     strings.TrimSpace(ci.Publisher),
		ISBN:          strings.TrimSpace(ci.GTIN),
		Tags:          joinUniqueCSV(ci.Genre, ci.Tags),
		Status:        normalizeSidecarStatus(ci.PublishingStatusTachiyomi),
	}
	if meta.Title == "" {
		meta.Title = strings.TrimSpace(ci.Title)
	}

	year := sidecarYearRe.FindString(strings.TrimSpace(ci.Year))
	if year != "" {
		meta.PublicationYear = year
		meta.PublishedAt = formatSidecarDate(year, ci.Month, ci.Day)
	}

	if meta.IsEmpty() {
		return nil, nil
	}
	return meta, nil
}

// ParseSeriesJSON parses both Mylar3/Komga nested series.json and Tachiyomi/Mihon flat series.json.
func ParseSeriesJSON(data []byte) (*SidecarMetadata, error) {
	trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var root map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &root); err != nil {
		return nil, err
	}

	obj := root
	if rawMeta, ok := root["metadata"]; ok {
		var nested map[string]json.RawMessage
		if err := json.Unmarshal(rawMeta, &nested); err == nil && len(nested) > 0 {
			obj = nested
		}
	}

	readStr := func(keys ...string) string {
		for _, k := range keys {
			raw, ok := obj[k]
			if !ok {
				continue
			}
			var s string
			if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
			var num int
			if err := json.Unmarshal(raw, &num); err == nil && num > 0 {
				return strconv.Itoa(num)
			}
		}
		return ""
	}

	readList := func(keys ...string) []string {
		var out []string
		for _, k := range keys {
			raw, ok := obj[k]
			if !ok {
				continue
			}
			var arr []string
			if err := json.Unmarshal(raw, &arr); err == nil {
				out = append(out, arr...)
				continue
			}
			var s string
			if err := json.Unmarshal(raw, &s); err == nil && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}

	authorsList := readList("authors", "author", "writer", "artist", "penciller")
	tagsList := readList("genres", "genre", "tags", "subjects")

	meta := &SidecarMetadata{
		Title:         readStr("name", "title"),
		OriginalTitle: readStr("original_title", "localized_series"),
		Description:   readStr("description_text", "description_formatted", "description", "summary"),
		Authors:       joinUniqueCSV(authorsList...),
		Publisher:     readStr("publisher"),
		PublishedAt:   readStr("published_at", "release_date", "date"),
		ISBN:          readStr("isbn", "gtin"),
		Tags:          joinUniqueCSV(tagsList...),
		Status:        normalizeSidecarStatus(readStr("status")),
	}

	yearStr := readStr("year", "publication_year")
	if yearStr == "" {
		yearStr = meta.PublishedAt
	}
	if y := sidecarYearRe.FindString(yearStr); y != "" {
		meta.PublicationYear = y
		if meta.PublishedAt == "" {
			meta.PublishedAt = y
		}
	}

	if meta.IsEmpty() {
		return nil, nil
	}
	return meta, nil
}

// ExtractComicInfoFromZipReader reads ComicInfo.xml from an already-opened zip.Reader.
func ExtractComicInfoFromZipReader(r *zip.Reader) (*SidecarMetadata, error) {
	if r == nil {
		return nil, nil
	}
	var target *zip.File
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(f.Name, "\\", "/")))
		if base == "comicinfo.xml" {
			target = f
			// Prefer root-level ComicInfo.xml over nested entries.
			if !strings.Contains(strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "./"), "/") {
				break
			}
		}
	}
	if target == nil {
		return nil, nil
	}

	rc, err := target.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	// Cap read at 2 MB to avoid pathological XML entries.
	data, err := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	return ParseComicInfoXML(data)
}

// ExtractArchiveComicInfo reads ComicInfo.xml from inside a .cbz/.zip archive if present.
func ExtractArchiveComicInfo(archivePath string) (*SidecarMetadata, error) {
	ext := strings.ToLower(filepath.Ext(archivePath))
	if ext != ".cbz" && ext != ".zip" {
		return nil, nil
	}
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	return ExtractComicInfoFromZipReader(&r.Reader)
}

// ReadSeriesSidecarMetadata reads and merges sidecar metadata for a series path.
// Priority: folder ComicInfo.xml > folder series.json > first .cbz/.zip embedded ComicInfo.xml.
func ReadSeriesSidecarMetadata(seriesPath string) (*SidecarMetadata, error) {
	info, err := os.Stat(seriesPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return ExtractArchiveComicInfo(seriesPath)
	}

	entries, err := os.ReadDir(seriesPath)
	if err != nil {
		return nil, err
	}

	var comicInfoPath, seriesJSONPath string
	var archivePaths []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		switch {
		case lower == "comicinfo.xml" && comicInfoPath == "":
			comicInfoPath = filepath.Join(seriesPath, name)
		case lower == "series.json" && seriesJSONPath == "":
			seriesJSONPath = filepath.Join(seriesPath, name)
		case strings.HasSuffix(lower, ".cbz") || strings.HasSuffix(lower, ".zip"):
			archivePaths = append(archivePaths, filepath.Join(seriesPath, name))
		}
	}

	merged := &SidecarMetadata{}
	if comicInfoPath != "" {
		if raw, rErr := os.ReadFile(comicInfoPath); rErr == nil {
			if m, pErr := ParseComicInfoXML(raw); pErr == nil && m != nil {
				merged.MergeMissing(m)
			}
		}
	}
	if seriesJSONPath != "" {
		if raw, rErr := os.ReadFile(seriesJSONPath); rErr == nil {
			if m, pErr := ParseSeriesJSON(raw); pErr == nil && m != nil {
				merged.MergeMissing(m)
			}
		}
	}
	if len(archivePaths) > 0 {
		sort.Strings(archivePaths)
		if m, aErr := ExtractArchiveComicInfo(archivePaths[0]); aErr == nil && m != nil {
			merged.MergeMissing(m)
		}
	}

	if merged.IsEmpty() {
		return nil, nil
	}
	return merged, nil
}

// FindSeriesSidecarCover returns the path to a standard local cover image sidecar
// (cover/folder/poster/thumbnail with .jpg/.jpeg/.png/.webp/.gif) inside seriesDir.
func FindSeriesSidecarCover(seriesDir string) string {
	info, err := os.Stat(seriesDir)
	if err != nil || !info.IsDir() {
		return ""
	}
	entries, err := os.ReadDir(seriesDir)
	if err != nil {
		return ""
	}

	candidates := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		ext := filepath.Ext(lower)
		switch ext {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif":
		default:
			continue
		}
		stem := strings.TrimSuffix(lower, ext)
		if _, exists := candidates[stem]; !exists {
			candidates[stem] = filepath.Join(seriesDir, name)
		}
	}

	for _, key := range []string{"cover", "folder", "poster", "thumbnail"} {
		if p, ok := candidates[key]; ok {
			return p
		}
	}
	return ""
}

// WriteSeriesComicInfo atomically writes a ComicRack/Komga-compatible ComicInfo.xml
// into seriesDir. Returns nil without writing if seriesDir is not a directory.
func WriteSeriesComicInfo(seriesDir string, meta SidecarMetadata) error {
	info, err := os.Stat(seriesDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return nil
	}

	year, month, day := splitSidecarDate(meta.PublicationYear, meta.PublishedAt)
	ci := comicInfoXML{
		XmlnsXsd:                  "http://www.w3.org/2001/XMLSchema",
		XmlnsXsi:                  "http://www.w3.org/2001/XMLSchema-instance",
		Series:                    strings.TrimSpace(meta.Title),
		LocalizedSeries:           strings.TrimSpace(meta.OriginalTitle),
		Summary:                   strings.TrimSpace(meta.Description),
		Writer:                    strings.TrimSpace(meta.Authors),
		Publisher:                 strings.TrimSpace(meta.Publisher),
		Year:                      year,
		Month:                     month,
		Day:                       day,
		Tags:                      strings.TrimSpace(meta.Tags),
		GTIN:                      strings.TrimSpace(meta.ISBN),
		PublishingStatusTachiyomi: formatComicInfoStatus(meta.Status),
	}

	encoded, err := xml.MarshalIndent(ci, "", "  ")
	if err != nil {
		return err
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	buf.Write(encoded)
	buf.WriteByte('\n')

	targetPath := filepath.Join(seriesDir, "ComicInfo.xml")
	tmpFile, err := os.CreateTemp(seriesDir, ".ComicInfo-*.xml.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	if _, err := tmpFile.Write(buf.Bytes()); err != nil {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

func joinUniqueCSV(values ...string) string {
	seen := make(map[string]struct{})
	var result []string
	for _, raw := range values {
		for _, part := range strings.Split(raw, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			key := strings.ToLower(item)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, item)
		}
	}
	return strings.Join(result, ", ")
}

func normalizeSidecarStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ongoing", "continuing", "publishing", "1", "연재중", "연재":
		return "ONGOING"
	case "completed", "ended", "complete", "finished", "2", "완결", "완":
		return "COMPLETED"
	case "hiatus", "on hiatus", "paused", "6", "휴재":
		return "HIATUS"
	default:
		return ""
	}
}

func formatComicInfoStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "ONGOING":
		return "Ongoing"
	case "COMPLETED":
		return "Completed"
	case "HIATUS":
		return "On Hiatus"
	default:
		return ""
	}
}

func formatSidecarDate(year, month, day string) string {
	y := strings.TrimSpace(year)
	if y == "" {
		return ""
	}
	m, mErr := strconv.Atoi(strings.TrimSpace(month))
	if mErr != nil || m < 1 || m > 12 {
		return y
	}
	d, dErr := strconv.Atoi(strings.TrimSpace(day))
	if dErr != nil || d < 1 || d > 31 {
		return fmt.Sprintf("%s-%02d", y, m)
	}
	return fmt.Sprintf("%s-%02d-%02d", y, m, d)
}

func splitSidecarDate(pubYear, pubAt string) (string, string, string) {
	year := sidecarYearRe.FindString(strings.TrimSpace(pubYear))
	rawAt := strings.TrimSpace(pubAt)
	if year == "" {
		year = sidecarYearRe.FindString(rawAt)
	}
	if rawAt == "" {
		return year, "", ""
	}
	parts := strings.Split(rawAt, "-")
	if len(parts) >= 2 && sidecarYearRe.MatchString(parts[0]) {
		m, mErr := strconv.Atoi(parts[1])
		if mErr == nil && m >= 1 && m <= 12 {
			if len(parts) >= 3 {
				d, dErr := strconv.Atoi(parts[2])
				if dErr == nil && d >= 1 && d <= 31 {
					return parts[0], strconv.Itoa(m), strconv.Itoa(d)
				}
			}
			return parts[0], strconv.Itoa(m), ""
		}
	}
	return year, "", ""
}
