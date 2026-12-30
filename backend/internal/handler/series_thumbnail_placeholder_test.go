package handler

import (
	"archive/zip"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/aha-hyeong/kumiho/backend/internal/config"
	"github.com/aha-hyeong/kumiho/backend/internal/database"
	"github.com/aha-hyeong/kumiho/backend/internal/model"
	"github.com/aha-hyeong/kumiho/backend/internal/repository"
)

func TestSeriesThumbnailCoverlessEpubRedirectsToPlaceholderWithCooldown(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	if err := database.Connect(dbPath); err != nil {
		t.Fatalf("database.Connect failed: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Create a minimal EPUB archive with no cover image
	epubPath := filepath.Join(tmpDir, "no-cover.epub")
	f, err := os.Create(epubPath)
	if err != nil {
		t.Fatalf("os.Create failed: %v", err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("mimetype")
	_, _ = w.Write([]byte("application/epub+zip"))
	_ = zw.Close()
	_ = f.Close()

	libRepo := repository.NewLibraryRepository()
	seriesRepo := repository.NewSeriesRepository()
	volumeRepo := repository.NewVolumeRepository()
	chapterRepo := repository.NewChapterRepository()

	lib := &model.Library{Name: "Books", Paths: []string{tmpDir}, Type: "LOCAL", LibraryType: "book"}
	if err := libRepo.Create(nil, lib); err != nil {
		t.Fatalf("libRepo.Create failed: %v", err)
	}
	series := &model.Series{LibraryID: lib.ID, Title: "Coverless EPUB", Path: tmpDir, Extension: "EPUB"}
	if err := seriesRepo.Create(nil, series); err != nil {
		t.Fatalf("seriesRepo.Create failed: %v", err)
	}
	vol := &model.Volume{SeriesID: series.ID, Title: "Vol 1", VolumeNumber: 1, Path: epubPath}
	if err := volumeRepo.Create(nil, vol); err != nil {
		t.Fatalf("volumeRepo.Create failed: %v", err)
	}
	ch := &model.Chapter{VolumeID: vol.ID, Title: "Ch 1", ChapterNumber: 1, Path: epubPath}
	if err := chapterRepo.Create(nil, ch); err != nil {
		t.Fatalf("chapterRepo.Create failed: %v", err)
	}

	h := NewImageHandler(
		repository.NewPageRepository(),
		chapterRepo,
		volumeRepo,
		seriesRepo,
		nil,
		&config.Config{DataDir: tmpDir},
	)

	app := fiber.New()
	app.Get("/api/v1/series/:id/thumbnail", func(c *fiber.Ctx) error {
		c.Locals("type", "series")
		c.Locals("role", model.RoleMaster)
		c.Locals("userID", "master-1")
		return h.GetThumbnail(c)
	})

	resp, err := app.Test(httptest.NewRequest("GET", "/api/v1/series/"+series.ID+"/thumbnail?width=400", nil), 5000)
	if err != nil {
		t.Fatalf("app.Test failed: %v", err)
	}
	if resp.StatusCode != fiber.StatusFound {
		t.Fatalf("expected 302 redirect to placeholder for coverless EPUB series, got %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/reading-kumiho.png" {
		t.Fatalf("expected redirect to /reading-kumiho.png, got %q", loc)
	}
	if !h.shouldSkipPdfThumbnailRetry("epub-series:" + epubPath) {
		t.Fatal("expected epub-series cooldown to be recorded after coverless extraction failure")
	}
}
