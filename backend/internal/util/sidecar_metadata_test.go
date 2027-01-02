package util

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestParseComicInfoXML(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0" encoding="utf-8"?>
<ComicInfo>
  <Series>슬램덩크</Series>
  <LocalizedSeries>SLAM DUNK</LocalizedSeries>
  <Summary>농구 만화의 전설</Summary>
  <Writer>이노우에 다케히코</Writer>
  <Penciller>이노우에 다케히코, 어시스턴트</Penciller>
  <Publisher>대원씨아이</Publisher>
  <Year>1990</Year>
  <Month>10</Month>
  <Day>1</Day>
  <Genre>스포츠, 학원</Genre>
  <Tags>농구, 스포츠</Tags>
  <GTIN>9788925200000</GTIN>
  <PublishingStatusTachiyomi>Completed</PublishingStatusTachiyomi>
</ComicInfo>`)

	meta, err := ParseComicInfoXML(xmlData)
	if err != nil {
		t.Fatalf("ParseComicInfoXML failed: %v", err)
	}
	if meta.Title != "슬램덩크" || meta.OriginalTitle != "SLAM DUNK" {
		t.Fatalf("unexpected title/originalTitle: %+v", meta)
	}
	if meta.Authors != "이노우에 다케히코, 어시스턴트" {
		t.Fatalf("Authors = %q, want deduped authors", meta.Authors)
	}
	if meta.PublicationYear != "1990" || meta.PublishedAt != "1990-10-01" {
		t.Fatalf("unexpected date: year=%q at=%q", meta.PublicationYear, meta.PublishedAt)
	}
	if meta.Tags != "스포츠, 학원, 농구" {
		t.Fatalf("Tags = %q, want deduped genre+tags", meta.Tags)
	}
	if meta.ISBN != "9788925200000" || meta.Status != "COMPLETED" {
		t.Fatalf("unexpected isbn/status: %+v", meta)
	}
}

func TestParseSeriesJSONMylarAndTachiyomi(t *testing.T) {
	t.Run("Mylar3 nested format", func(t *testing.T) {
		raw := []byte(`{
			"version": "1.0.2",
			"metadata": {
				"name": "나이트런",
				"description_text": "우주 괴수와의 전쟁",
				"status": "Continuing",
				"year": 2009,
				"publisher": "네이버 웹툰",
				"author": "김성민",
				"genres": ["SF", "액션"]
			}
		}`)
		meta, err := ParseSeriesJSON(raw)
		if err != nil {
			t.Fatalf("ParseSeriesJSON failed: %v", err)
		}
		if meta.Title != "나이트런" || meta.Authors != "김성민" || meta.Status != "ONGOING" || meta.PublicationYear != "2009" || meta.Tags != "SF, 액션" {
			t.Fatalf("unexpected parsed Mylar3 metadata: %+v", meta)
		}
	})

	t.Run("Tachiyomi flat format", func(t *testing.T) {
		raw := []byte(`{
			"title": "신의 탑",
			"author": "SIU",
			"artist": "SIU",
			"description": "탑을 오르는 이야기",
			"genre": ["판타지", "액션"],
			"status": "2"
		}`)
		meta, err := ParseSeriesJSON(raw)
		if err != nil {
			t.Fatalf("ParseSeriesJSON failed: %v", err)
		}
		if meta.Title != "신의 탑" || meta.Authors != "SIU" || meta.Status != "COMPLETED" || meta.Tags != "판타지, 액션" {
			t.Fatalf("unexpected parsed Tachiyomi metadata: %+v", meta)
		}
	})
}

func TestReadSeriesSidecarMetadataPriorityAndWriteRoundTrip(t *testing.T) {
	dir := t.TempDir()

	// Create .cbz with embedded ComicInfo.xml containing Publisher + ISBN.
	cbzPath := filepath.Join(dir, "01.cbz")
	zf, err := os.Create(cbzPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("ComicInfo.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<ComicInfo><Publisher>CBZ출판사</Publisher><GTIN>9780000000001</GTIN><Writer>CBZ작가</Writer></ComicInfo>`))
	_ = zw.Close()
	_ = zf.Close()

	// Create folder series.json with Author + Description (higher priority than CBZ).
	if err := os.WriteFile(filepath.Join(dir, "series.json"), []byte(`{"author":"JSON작가","description":"JSON설명"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	merged, err := ReadSeriesSidecarMetadata(dir)
	if err != nil {
		t.Fatalf("ReadSeriesSidecarMetadata failed: %v", err)
	}
	if merged.Authors != "JSON작가" {
		t.Fatalf("Authors = %q, want JSON작가 (series.json should beat CBZ)", merged.Authors)
	}
	if merged.Publisher != "CBZ출판사" || merged.ISBN != "9780000000001" {
		t.Fatalf("expected missing fields to merge from CBZ ComicInfo.xml: %+v", merged)
	}

	// Write ComicInfo.xml and verify round-trip takes highest priority.
	outDir := t.TempDir()
	want := SidecarMetadata{
		Title:           "테스트 작품",
		OriginalTitle:   "Test Series",
		Description:     "줄거리 내용",
		Authors:         "홍길동",
		Publisher:       "테스트출판사",
		PublicationYear: "2024",
		PublishedAt:     "2024-05-12",
		ISBN:            "9781234567890",
		Tags:            "판타지, 액션",
		Status:          "ONGOING",
	}
	if err := WriteSeriesComicInfo(outDir, want); err != nil {
		t.Fatalf("WriteSeriesComicInfo failed: %v", err)
	}
	got, err := ReadSeriesSidecarMetadata(outDir)
	if err != nil || got == nil {
		t.Fatalf("ReadSeriesSidecarMetadata round-trip failed: %v", err)
	}
	if *got != want {
		t.Fatalf("round-trip mismatch:\n got: %+v\nwant: %+v", *got, want)
	}
}

func TestFindSeriesSidecarCover(t *testing.T) {
	dir := t.TempDir()
	if got := FindSeriesSidecarCover(dir); got != "" {
		t.Fatalf("expected empty cover, got %q", got)
	}

	poster := filepath.Join(dir, "poster.png")
	if err := os.WriteFile(poster, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindSeriesSidecarCover(dir); got != poster {
		t.Fatalf("got %q, want %q", got, poster)
	}

	cover := filepath.Join(dir, "Cover.JPG")
	if err := os.WriteFile(cover, []byte("jpg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := FindSeriesSidecarCover(dir); got != cover {
		t.Fatalf("got %q, want %q (cover should beat poster)", got, cover)
	}
}
