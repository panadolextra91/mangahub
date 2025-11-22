package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"sync"
	"time"

	"mangahub/internal/auth"
	"mangahub/internal/database"
)

var (
	db              *sql.DB
	connections     = make(map[string][]net.Conn) // map[userID][]net.Conn
	connectionsLock sync.RWMutex
)

// Session represents an active TCP connection session
type Session struct {
	Conn   net.Conn
	UserID string
}

// AuthMessage represents the authentication message from client
type AuthMessage struct {
	Type  string `json:"type"`
	Token string `json:"token"`
}

// ProgressUpdate represents a progress update message
type ProgressUpdate struct {
	Type      string `json:"type"`
	MangaID   string `json:"manga_id"`
	Chapter   int    `json:"chapter"`
	Status    string `json:"status,omitempty"`
}

// ErrorMessage represents an error response
type ErrorMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// SuccessMessage represents a success response
type SuccessMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func main() {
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

	// Start TCP server on port 9090
	port := "9090"
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to start TCP server on port %s: %v", port, err)
	}
	defer listener.Close()

	log.Printf("TCP Progress Sync Server listening on port %s", port)

	// Accept connections
	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Printf("Error accepting connection: %v", err)
			continue
		}

		// Handle each connection in a goroutine
		go handleConnection(conn)
	}
}

// handleConnection handles a single TCP connection
func handleConnection(conn net.Conn) {
	defer conn.Close()

	log.Printf("New connection from %s", conn.RemoteAddr())

	// Set read deadline for authentication (30 seconds)
	conn.SetReadDeadline(time.Now().Add(30 * time.Second))

	// Read first message (should be authentication)
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		log.Printf("Failed to read from connection %s", conn.RemoteAddr())
		return
	}

	authData := scanner.Bytes()
	var authMsg AuthMessage
	if err := json.Unmarshal(authData, &authMsg); err != nil {
		sendError(conn, "Invalid message format")
		return
	}

	// Validate token
	if authMsg.Type != "auth" || authMsg.Token == "" {
		sendError(conn, "Authentication required")
		return
	}

	userID, err := auth.ValidateToken(authMsg.Token)
	if err != nil {
		sendError(conn, "Invalid or expired token")
		return
	}

	// Remove read deadline
	conn.SetReadDeadline(time.Time{})

	// Send success message
	sendSuccess(conn, "Authentication successful")

	// Add connection to map
	addConnection(userID, conn)
	defer removeConnection(userID, conn)

	log.Printf("User %s authenticated from %s", userID, conn.RemoteAddr())

	// Handle messages
	for scanner.Scan() {
		data := scanner.Bytes()
		var msg map[string]interface{}
		if err := json.Unmarshal(data, &msg); err != nil {
			sendError(conn, "Invalid JSON format")
			continue
		}

		msgType, ok := msg["type"].(string)
		if !ok {
			sendError(conn, "Missing message type")
			continue
		}

		switch msgType {
		case "ProgressUpdate":
			handleProgressUpdate(conn, userID, data)
		default:
			sendError(conn, fmt.Sprintf("Unknown message type: %s", msgType))
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error reading from connection %s: %v", conn.RemoteAddr(), err)
	}

	log.Printf("Connection closed for user %s from %s", userID, conn.RemoteAddr())
}

// handleProgressUpdate processes a progress update message
func handleProgressUpdate(conn net.Conn, userID string, data []byte) {
	var update ProgressUpdate
	if err := json.Unmarshal(data, &update); err != nil {
		sendError(conn, "Invalid ProgressUpdate format")
		return
	}

	if update.MangaID == "" {
		sendError(conn, "MangaID is required")
		return
	}

	// Set default status if not provided
	if update.Status == "" {
		update.Status = "reading"
	}

	// Update database
	_, err := db.Exec(
		`INSERT INTO user_progress (user_id, manga_id, current_chapter, status, updated_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(user_id, manga_id) DO UPDATE SET
		 current_chapter = excluded.current_chapter,
		 status = excluded.status,
		 updated_at = excluded.updated_at`,
		userID, update.MangaID, update.Chapter, update.Status, time.Now(),
	)

	if err != nil {
		log.Printf("Error updating progress for user %s: %v", userID, err)
		sendError(conn, "Failed to update progress")
		return
	}

	log.Printf("Progress updated: User=%s, Manga=%s, Chapter=%d", userID, update.MangaID, update.Chapter)

	// Broadcast to all other connections for this user
	broadcastToUser(userID, conn, data)
}

// addConnection adds a connection to the connections map
func addConnection(userID string, conn net.Conn) {
	connectionsLock.Lock()
	defer connectionsLock.Unlock()
	connections[userID] = append(connections[userID], conn)
}

// removeConnection removes a connection from the connections map
func removeConnection(userID string, conn net.Conn) {
	connectionsLock.Lock()
	defer connectionsLock.Unlock()

	conns := connections[userID]
	for i, c := range conns {
		if c == conn {
			connections[userID] = append(conns[:i], conns[i+1:]...)
			break
		}
	}

	// Remove user entry if no connections left
	if len(connections[userID]) == 0 {
		delete(connections, userID)
	}
}

// broadcastToUser sends a message to all connections for a user except the sender
func broadcastToUser(userID string, sender net.Conn, message []byte) {
	connectionsLock.RLock()
	conns := make([]net.Conn, len(connections[userID]))
	copy(conns, connections[userID])
	connectionsLock.RUnlock()

	sentCount := 0
	for _, conn := range conns {
		if conn != sender {
			// Add newline for scanner to read
			messageWithNewline := append(message, '\n')
			if _, err := conn.Write(messageWithNewline); err != nil {
				log.Printf("Error broadcasting to connection: %v", err)
			} else {
				sentCount++
			}
		}
	}

	if sentCount > 0 {
		log.Printf("Broadcasted progress update to %d connection(s) for user %s", sentCount, userID)
	}
}

// sendError sends an error message to the client
func sendError(conn net.Conn, message string) {
	msg := ErrorMessage{
		Type:    "error",
		Message: message,
	}
	data, _ := json.Marshal(msg)
	conn.Write(append(data, '\n'))
}

// sendSuccess sends a success message to the client
func sendSuccess(conn net.Conn, message string) {
	msg := SuccessMessage{
		Type:    "success",
		Message: message,
	}
	data, _ := json.Marshal(msg)
	conn.Write(append(data, '\n'))
}

