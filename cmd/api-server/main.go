package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"mangahub/internal/auth"
	"mangahub/internal/database"
	"mangahub/internal/models"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

var db *sql.DB

func main() {
	// Initialize Gin
	r := gin.Default()

	// Connect to SQLite database
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "mangahub.db"
	}

	var err error
	db, err = database.InitDB(dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	// Seed dummy data
	if err := seedDummyData(); err != nil {
		log.Printf("Warning: Failed to seed dummy data: %v", err)
	}

	// Auth endpoints
	authGroup := r.Group("/auth")
	{
		authGroup.POST("/register", registerHandler)
		authGroup.POST("/login", loginHandler)
	}

	// Manga endpoints
	mangaGroup := r.Group("/manga")
	{
		mangaGroup.GET("", getMangaListHandler)
		mangaGroup.GET("/:id", getMangaByIDHandler)
	}

	// Start server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Server starting on port %s", port)
	if err := r.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}

// RegisterRequest represents the registration request
type RegisterRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// LoginRequest represents the login request
type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// registerHandler handles user registration
func registerHandler(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Check if username already exists
	var existingID string
	err := db.QueryRow("SELECT id FROM users WHERE username = ?", req.Username).Scan(&existingID)
	if err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Username already exists"})
		return
	} else if err != sql.ErrNoRows {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Generate user ID
	userID := fmt.Sprintf("user_%d", time.Now().UnixNano())

	// Insert user
	_, err = db.Exec(
		"INSERT INTO users (id, username, password_hash, created_at) VALUES (?, ?, ?, ?)",
		userID, req.Username, string(hashedPassword), time.Now(),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "User created successfully",
		"user_id": userID,
	})
}

// loginHandler handles user login
func loginHandler(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Get user from database
	var user models.User
	err := db.QueryRow(
		"SELECT id, username, password_hash FROM users WHERE username = ?",
		req.Username,
	).Scan(&user.ID, &user.Username, &user.PasswordHash)

	if err == sql.ErrNoRows {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	// Verify password
	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password))
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid credentials"})
		return
	}

	// Generate JWT token
	token, err := auth.GenerateToken(user.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate token"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"user_id": user.ID,
	})
}

// getMangaListHandler handles GET /manga with query parameters
func getMangaListHandler(c *gin.Context) {
	search := c.Query("search")
	genre := c.Query("genre")

	query := "SELECT id, title, author, genres, status, total_chapters, description FROM manga WHERE 1=1"
	args := []interface{}{}

	if search != "" {
		query += " AND (title LIKE ? OR author LIKE ? OR description LIKE ?)"
		searchPattern := "%" + search + "%"
		args = append(args, searchPattern, searchPattern, searchPattern)
	}

	if genre != "" {
		query += " AND genres LIKE ?"
		args = append(args, "%"+genre+"%")
	}

	rows, err := db.Query(query, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to query manga"})
		return
	}
	defer rows.Close()

	var mangaList []models.Manga
	for rows.Next() {
		var m models.Manga
		err := rows.Scan(&m.ID, &m.Title, &m.Author, &m.Genres, &m.Status, &m.TotalChapters, &m.Description)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to scan manga"})
			return
		}
		mangaList = append(mangaList, m)
	}

	if err = rows.Err(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Error iterating manga"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"manga": mangaList})
}

// getMangaByIDHandler handles GET /manga/:id
func getMangaByIDHandler(c *gin.Context) {
	mangaID := c.Param("id")

	var m models.Manga
	err := db.QueryRow(
		"SELECT id, title, author, genres, status, total_chapters, description FROM manga WHERE id = ?",
		mangaID,
	).Scan(&m.ID, &m.Title, &m.Author, &m.Genres, &m.Status, &m.TotalChapters, &m.Description)

	if err == sql.ErrNoRows {
		c.JSON(http.StatusNotFound, gin.H{"error": "Manga not found"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Database error"})
		return
	}

	c.JSON(http.StatusOK, m)
}

// seedDummyData inserts sample manga if the table is empty
func seedDummyData() error {
	// Check if manga table is empty
	var count int
	err := db.QueryRow("SELECT COUNT(*) FROM manga").Scan(&count)
	if err != nil {
		return fmt.Errorf("failed to check manga count: %w", err)
	}

	if count > 0 {
		return nil // Table already has data
	}

	// Sample manga data
	sampleManga := []models.Manga{
		{
			ID:            "manga_1",
			Title:         "One Piece",
			Author:        "Eiichiro Oda",
			Genres:        "Adventure, Comedy, Drama, Fantasy, Shounen",
			Status:        "Ongoing",
			TotalChapters: 1100,
			Description:   "Follow Monkey D. Luffy and his pirate crew as they search for the ultimate treasure, the One Piece, to become the next Pirate King.",
		},
		{
			ID:            "manga_2",
			Title:         "Naruto",
			Author:        "Masashi Kishimoto",
			Genres:        "Action, Adventure, Comedy, Martial Arts, Shounen",
			Status:        "Completed",
			TotalChapters: 700,
			Description:   "The story of Naruto Uzumaki, a young ninja who seeks recognition from his peers and dreams of becoming the Hokage, the leader of his village.",
		},
		{
			ID:            "manga_3",
			Title:         "Attack on Titan",
			Author:        "Hajime Isayama",
			Genres:        "Action, Drama, Horror, Mystery, Shounen",
			Status:        "Completed",
			TotalChapters: 139,
			Description:   "Humanity fights for survival against the Titans, giant humanoid creatures that devour humans seemingly without reason.",
		},
		{
			ID:            "manga_4",
			Title:         "Demon Slayer",
			Author:        "Koyoharu Gotouge",
			Genres:        "Action, Historical, Supernatural, Shounen",
			Status:        "Completed",
			TotalChapters: 205,
			Description:   "Tanjiro Kamado becomes a demon slayer after his family is slaughtered and his sister is turned into a demon.",
		},
		{
			ID:            "manga_5",
			Title:         "My Hero Academia",
			Author:        "Kohei Horikoshi",
			Genres:        "Action, Comedy, School, Shounen, Super Power",
			Status:        "Ongoing",
			TotalChapters: 400,
			Description:   "In a world where most people have superpowers, Izuku Midoriya dreams of becoming a hero despite being born without powers.",
		},
	}

	// Insert sample manga
	for _, m := range sampleManga {
		_, err := db.Exec(
			"INSERT INTO manga (id, title, author, genres, status, total_chapters, description) VALUES (?, ?, ?, ?, ?, ?, ?)",
			m.ID, m.Title, m.Author, m.Genres, m.Status, m.TotalChapters, m.Description,
		)
		if err != nil {
			return fmt.Errorf("failed to insert manga %s: %w", m.Title, err)
		}
	}

	log.Println("Successfully seeded 5 sample manga")
	return nil
}

