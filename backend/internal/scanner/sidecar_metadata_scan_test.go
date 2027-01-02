package scanner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/aha-hyeong/kumiho/backend/internal/config"
	"github.com/aha-hyeong/kumiho/backend/internal/database"
	"github.com/aha-hyeong/kumiho/backend/internal/model"
	"github.com/aha-hyeong/kumiho/backend/internal/repository"
)

func TestScanPopulatesSidecarMetadataAndPreservesManualDBEdits(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sidecar-scan.db")
	if err := database.Connect(dbPath); err != nil {
		t.Fatalf("database.Connect failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	libDir := t.TempDir()

	// Series 1: Folder ComicInfo.xml + CBZ with embedded volume ComicInfo.xml
	s1Dir := filepath.Join(libDir, "슬램덩크")
	if err := os.MkdirAll(s1Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1Dir, "ComicInfo.xml"), []byte(`<?xml version="1.0" encoding="utf-8"?>
<ComicInfo>
  <Series>슬램덩크</Series>
  <LocalizedSeries>SLAM DUNK</LocalizedSeries>
  <Summary>폴더 사이드카 줄거리</Summary>
  <Writer>이노우에 다케히코</Writer>
  <Publisher>대원씨아이</Publisher>
  <Year>1990</Year>
  <Genre>스포츠, 학원</Genre>
  <GTIN>9788925200000</GTIN>
  <PublishingStatusTachiyomi>Completed</PublishingStatusTachiyomi>
</ComicInfo>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s1Dir, "cover.jpg"), []byte("series-cover"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestZipArchive(t, filepath.Join(s1Dir, "01권.cbz"), map[string][]byte{
		"001.jpg": []byte("fake-jpg"),
		"ComicInfo.xml": []byte(`<ComicInfo><Summary>1권 줄거리</Summary><Writer>이노우에</Writer><Year>1991</Year></ComicInfo>`),
	})

	// Series 2: Folder series.json (Tachiyomi/Mihon format)
	s2Dir := filepath.Join(libDir, "나이트런")
	if err := os.MkdirAll(s2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s2Dir, "series.json"), []byte(`{
		"title": "나이트런",
		"author": "김성민",
		"description": "우주 괴수와의 전쟁",
		"genre": ["SF", "액션"],
		"status": "1"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestZipArchive(t, filepath.Join(s2Dir, "001화.cbz"), map[string][]byte{
		"001.jpg": []byte("fake-jpg"),
	})

	libRepo := repository.NewLibraryRepository()
	lib := &model.Library{Name: "Comics", Paths: []string{libDir}, LibraryType: "book"}
	if err := libRepo.Create(nil, lib); err != nil {
		t.Fatalf("create library: %v", err)
	}

	seriesRepo := repository.NewSeriesRepository()
	volumeRepo := repository.NewVolumeRepository()
	chapterRepo := repository.NewChapterRepository()
	pageRepo := repository.NewPageRepository()
	settingRepo := repository.NewSettingRepository()

	sc := NewScanner(libRepo, seriesRepo, volumeRepo, chapterRepo, pageRepo, settingRepo, &config.Config{DataDir: t.TempDir()})
	if _, err := sc.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatalf("ScanLibrary failed: %v", err)
	}

	seriesList, err := seriesRepo.FindByLibraryID(nil, lib.ID, "")
	if err != nil {
		t.Fatalf("FindByLibraryID failed: %v", err)
	}
	if len(seriesList) != 2 {
		t.Fatalf("expected 2 series, got %d", len(seriesList))
	}

	byTitle := make(map[string]*model.Series, len(seriesList))
	for i := range seriesList {
		byTitle[seriesList[i].Title] = &seriesList[i]
	}

	s1 := byTitle["슬램덩크"]
	if s1 == nil || s1.Metadata == nil {
		t.Fatalf("슬램덩크 series/metadata missing")
	}
	if s1.Metadata.Authors != "이노우에 다케히코" || s1.Metadata.Publisher != "대원씨아이" || s1.Metadata.PublicationYear != "1990" || s1.Metadata.ISBN != "9788925200000" || s1.Metadata.Status != "COMPLETED" || s1.Description != "폴더 사이드카 줄거리" {
		t.Fatalf("unexpected 슬램덩크 metadata: desc=%q meta=%+v", s1.Description, s1.Metadata)
	}
	wantCover := filepath.Join(s1Dir, "cover.jpg")
	if s1.ThumbnailPath == nil || *s1.ThumbnailPath != wantCover {
		t.Fatalf("슬램덩크 ThumbnailPath = %v, want %q", s1.ThumbnailPath, wantCover)
	}

	vols, err := volumeRepo.FindBySeriesID(nil, s1.ID)
	if err != nil || len(vols) != 1 {
		t.Fatalf("expected 1 volume for 슬램덩크, got %d (err=%v)", len(vols), err)
	}
	if vols[0].Authors != "이노우에" || vols[0].Description != "1권 줄거리" || vols[0].PublicationYear != "1991" {
		t.Fatalf("unexpected volume ComicInfo metadata: %+v", vols[0])
	}

	s2 := byTitle["나이트런"]
	if s2 == nil || s2.Metadata == nil {
		t.Fatalf("나이트런 series/metadata missing")
	}
	if s2.Metadata.Authors != "김성민" || s2.Metadata.Tags != "SF, 액션" || s2.Metadata.Status != "ONGOING" {
		t.Fatalf("unexpected 나이트런 metadata: %+v", s2.Metadata)
	}

	// Simulate manual DB edit on 나이트런 Authors, then add Publisher to series.json and rescan.
	s2.Metadata.Authors = "수동 수정 작가"
	if err := seriesRepo.UpdatePreservingUpdatedAt(nil, s2); err != nil {
		t.Fatalf("manual update failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s2Dir, "series.json"), []byte(`{
		"title": "나이트런",
		"author": "김성민",
		"publisher": "네이버 웹툰"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.ScanLibrary(context.Background(), lib); err != nil {
		t.Fatalf("rescan failed: %v", err)
	}

	reloaded, err := seriesRepo.FindByID(nil, s2.ID, "")
	if err != nil || reloaded == nil || reloaded.Metadata == nil {
		t.Fatalf("reload failed: %v", err)
	}
	if reloaded.Metadata.Authors != "수동 수정 작가" {
		t.Fatalf("rescan overwrote manual DB author: got %q", reloaded.Metadata.Authors)
	}
	if reloaded.Metadata.Publisher != "네이버 웹툰" {
		t.Fatalf("rescan failed to fill empty publisher from sidecar: got %q", reloaded.Metadata.Publisher)
	}
}
