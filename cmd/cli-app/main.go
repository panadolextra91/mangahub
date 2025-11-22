package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spf13/cobra"
)

const (
	sessionFile = "session.json"
	apiBaseURL  = "http://localhost:8080"
	wsURL       = "ws://localhost:9093/ws"
	tcpAddr     = "localhost:9090"
)

// Session represents the stored session data
type Session struct {
	Token    string    `json:"token"`
	UserID   string    `json:"user_id"`
	Username string    `json:"username"`
	Expires  time.Time `json:"expires"`
}

// LoginRequest represents login request
type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// LoginResponse represents login response
type LoginResponse struct {
	Token  string `json:"token"`
	UserID string `json:"user_id"`
}

// MangaResponse represents manga list response
type MangaResponse struct {
	Manga []Manga `json:"manga"`
}

// Manga represents a manga entry
type Manga struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Author        string `json:"author"`
	Genres        string `json:"genres"`
	Status        string `json:"status"`
	TotalChapters int    `json:"total_chapters"`
	Description   string `json:"description"`
}

var rootCmd = &cobra.Command{
	Use:   "mangahub",
	Short: "MangaHub CLI - Network Programming Project",
	Long:  "A CLI application for interacting with MangaHub services",
}

var authCmd = &cobra.Command{
	Use:   "auth",
	Short: "Authentication commands",
}

var loginCmd = &cobra.Command{
	Use:   "login",
	Short: "Login and save JWT token",
	Run:   runLogin,
}

var mangaCmd = &cobra.Command{
	Use:   "manga",
	Short: "Manga-related commands",
}

var searchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search for manga",
	Args:  cobra.MaximumNArgs(1),
	Run:   runSearch,
}

var chatCmd = &cobra.Command{
	Use:   "chat",
	Short: "Chat commands",
}

var joinCmd = &cobra.Command{
	Use:   "join",
	Short: "Join the chat room via WebSocket",
	Run:   runChat,
}

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Sync commands",
}

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start listening for sync updates via TCP",
	Run:   runSync,
}

func init() {
	rootCmd.AddCommand(authCmd)
	authCmd.AddCommand(loginCmd)

	rootCmd.AddCommand(mangaCmd)
	mangaCmd.AddCommand(searchCmd)

	rootCmd.AddCommand(chatCmd)
	chatCmd.AddCommand(joinCmd)

	rootCmd.AddCommand(syncCmd)
	syncCmd.AddCommand(startCmd)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// loadSession loads the session from session.json
func loadSession() (*Session, error) {
	data, err := os.ReadFile(sessionFile)
	if err != nil {
		return nil, err
	}

	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, err
	}

	// Check if session is expired
	if time.Now().After(session.Expires) {
		return nil, fmt.Errorf("session expired")
	}

	return &session, nil
}

// saveSession saves the session to session.json
func saveSession(token, userID string) error {
	session := Session{
		Token:   token,
		UserID:  userID,
		Expires: time.Now().Add(24 * time.Hour),
	}

	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(sessionFile, data, 0600)
}

// requireSession ensures a valid session exists
func requireSession() (*Session, error) {
	session, err := loadSession()
	if err != nil {
		return nil, fmt.Errorf("not authenticated. Please run 'mangahub auth login' first")
	}
	return session, nil
}

// runLogin handles the login command
func runLogin(cmd *cobra.Command, args []string) {
	reader := bufio.NewReader(os.Stdin)

	fmt.Print("Username: ")
	username, _ := reader.ReadString('\n')
	username = strings.TrimSpace(username)

	fmt.Print("Password: ")
	password, _ := reader.ReadString('\n')
	password = strings.TrimSpace(password)

	if username == "" || password == "" {
		fmt.Fprintf(os.Stderr, "Error: Username and password are required\n")
		os.Exit(1)
	}

	// Create login request
	loginReq := LoginRequest{
		Username: username,
		Password: password,
	}

	jsonData, err := json.Marshal(loginReq)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Send POST request
	resp, err := http.Post(apiBaseURL+"/auth/login", "application/json", strings.NewReader(string(jsonData)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error connecting to server: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		fmt.Fprintf(os.Stderr, "Error: Login failed - %s\n", string(body))
		os.Exit(1)
	}

	// Parse response
	var loginResp LoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&loginResp); err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing response: %v\n", err)
		os.Exit(1)
	}

	// Save session
	if err := saveSession(loginResp.Token, loginResp.UserID); err != nil {
		fmt.Fprintf(os.Stderr, "Error saving session: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Login successful! Session saved to %s\n", sessionFile)
}

// runSearch handles the manga search command
func runSearch(cmd *cobra.Command, args []string) {
	var query string
	if len(args) > 0 {
		query = args[0]
	}

	// Build URL with query parameters
	u, err := url.Parse(apiBaseURL + "/manga")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	q := u.Query()
	if query != "" {
		q.Set("search", query)
	}
	u.RawQuery = q.Encode()

	// Create request
	req, err := http.NewRequest("GET", u.String(), nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Add auth header if session exists (optional for manga search)
	if session, err := loadSession(); err == nil {
		req.Header.Set("Authorization", "Bearer "+session.Token)
	}

	// Send request
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error connecting to server: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		fmt.Fprintf(os.Stderr, "Error: Request failed - %s\n", string(body))
		os.Exit(1)
	}

	// Parse response
	var mangaResp MangaResponse
	if err := json.NewDecoder(resp.Body).Decode(&mangaResp); err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing response: %v\n", err)
		os.Exit(1)
	}

	// Display results in table
	displayMangaTable(mangaResp.Manga)
}

// displayMangaTable displays manga in a formatted table
func displayMangaTable(mangaList []Manga) {
	if len(mangaList) == 0 {
		fmt.Println("No manga found.")
		return
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "ID\tTitle\tAuthor\tStatus\tChapters\tGenres")
	fmt.Fprintln(w, "---\t-----\t------\t------\t--------\t------")

	for _, m := range mangaList {
		// Truncate long fields
		title := m.Title
		if len(title) > 30 {
			title = title[:27] + "..."
		}
		author := m.Author
		if len(author) > 20 {
			author = author[:17] + "..."
		}
		genres := m.Genres
		if len(genres) > 25 {
			genres = genres[:22] + "..."
		}

		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%d\t%s\n",
			m.ID, title, author, m.Status, m.TotalChapters, genres)
	}

	w.Flush()
	fmt.Printf("\nFound %d manga(s)\n", len(mangaList))
}

// runChat handles the chat join command
func runChat(cmd *cobra.Command, args []string) {
	session, err := requireSession()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Connect to WebSocket
	header := make(http.Header)
	header.Set("Authorization", "Bearer "+session.Token)

	dialer := websocket.Dialer{}
	conn, _, err := dialer.Dial(wsURL, header)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error connecting to WebSocket: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	fmt.Println("Connected to chat! Type messages and press Enter. Type 'exit' to quit.")

	// Goroutine to read messages from WebSocket
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, message, err := conn.ReadMessage()
			if err != nil {
				if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
					fmt.Fprintf(os.Stderr, "\nWebSocket error: %v\n", err)
				}
				return
			}
			fmt.Printf("\n[Chat] %s\n", string(message))
			fmt.Print("> ")
		}
	}()

	// Read from stdin and send to WebSocket
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("> ")
		text, _ := reader.ReadString('\n')
		text = strings.TrimSpace(text)

		if text == "exit" {
			break
		}

		if text == "" {
			continue
		}

		if err := conn.WriteMessage(websocket.TextMessage, []byte(text)); err != nil {
			fmt.Fprintf(os.Stderr, "Error sending message: %v\n", err)
			break
		}
	}

	// Close connection
	conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	<-done
	fmt.Println("Disconnected from chat.")
}

// runSync handles the sync start command
func runSync(cmd *cobra.Command, args []string) {
	session, err := requireSession()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Connect to TCP server
	conn, err := net.Dial("tcp", tcpAddr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error connecting to TCP server: %v\n", err)
		os.Exit(1)
	}
	defer conn.Close()

	fmt.Println("Connected to sync server. Listening for updates...")

	// Send authentication
	authMsg := map[string]string{
		"type":  "auth",
		"token": session.Token,
	}

	authJSON, _ := json.Marshal(authMsg)
	authJSON = append(authJSON, '\n')

	if _, err := conn.Write(authJSON); err != nil {
		fmt.Fprintf(os.Stderr, "Error sending authentication: %v\n", err)
		os.Exit(1)
	}

	// Read response
	scanner := bufio.NewScanner(conn)
	if scanner.Scan() {
		var resp map[string]interface{}
		if err := json.Unmarshal(scanner.Bytes(), &resp); err == nil {
			if resp["type"] == "success" {
				fmt.Println("Authentication successful!")
			} else if resp["type"] == "error" {
				fmt.Fprintf(os.Stderr, "Authentication failed: %v\n", resp["message"])
				os.Exit(1)
			}
		}
	}

	// Listen for incoming messages
	for scanner.Scan() {
		data := scanner.Bytes()
		var msg map[string]interface{}
		if err := json.Unmarshal(data, &msg); err == nil {
			if msg["type"] == "ProgressUpdate" {
				mangaID, _ := msg["manga_id"].(string)
				chapter, _ := msg["chapter"].(float64)
				fmt.Printf("Sync Update Received: MangaID=%s, Chapter=%.0f\n", mangaID, chapter)
			} else {
				fmt.Printf("Sync Update Received: %s\n", string(data))
			}
		} else {
			fmt.Printf("Sync Update Received: %s\n", string(data))
		}
	}

	if err := scanner.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "Error reading from server: %v\n", err)
	}
}

