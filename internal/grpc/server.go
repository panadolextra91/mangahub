package grpc

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"mangahub/pkg/proto"
)

// MangaServer implements the MangaServiceServer interface
type MangaServer struct {
	proto.UnimplementedMangaServiceServer
	db *sql.DB
}

// NewMangaServer creates a new MangaServer instance
func NewMangaServer(db *sql.DB) *MangaServer {
	return &MangaServer{
		db: db,
	}
}

// GetManga retrieves manga details by ID
func (s *MangaServer) GetManga(ctx context.Context, req *proto.GetMangaRequest) (*proto.MangaResponse, error) {
	if req.Id == "" {
		return nil, fmt.Errorf("manga ID is required")
	}

	var id, title, author, status string
	err := s.db.QueryRow(
		"SELECT id, title, author, status FROM manga WHERE id = ?",
		req.Id,
	).Scan(&id, &title, &author, &status)

	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("manga with ID %s not found", req.Id)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query manga: %w", err)
	}

	return &proto.MangaResponse{
		Id:     id,
		Title:  title,
		Author: author,
		Status: status,
	}, nil
}

// UpdateProgress updates user reading progress
func (s *MangaServer) UpdateProgress(ctx context.Context, req *proto.UpdateProgressRequest) (*proto.UpdateProgressResponse, error) {
	if req.UserId == "" {
		return nil, fmt.Errorf("user ID is required")
	}
	if req.MangaId == "" {
		return nil, fmt.Errorf("manga ID is required")
	}
	if req.Chapter < 0 {
		return nil, fmt.Errorf("chapter must be non-negative")
	}

	// Set default status if not provided
	status := "reading"

	// Update or insert user progress
	_, err := s.db.Exec(
		`INSERT INTO user_progress (user_id, manga_id, current_chapter, status, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, manga_id) DO UPDATE SET
		 current_chapter = excluded.current_chapter,
		 status = excluded.status,
		 updated_at = excluded.updated_at`,
		req.UserId, req.MangaId, req.Chapter, status, time.Now(),
	)

	if err != nil {
		return &proto.UpdateProgressResponse{
			Success: false,
		}, fmt.Errorf("failed to update progress: %w", err)
	}

	return &proto.UpdateProgressResponse{
		Success: true,
	}, nil
}

