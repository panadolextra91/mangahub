package main

import (
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
)

var (
	subscribers []net.UDPAddr
	subsLock    sync.RWMutex
)

func main() {
	// Create UDP address
	addr, err := net.ResolveUDPAddr("udp", ":9091")
	if err != nil {
		log.Fatalf("Failed to resolve UDP address: %v", err)
	}

	// Create UDP connection
	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Fatalf("Failed to listen on UDP port 9091: %v", err)
	}
	defer conn.Close()

	log.Printf("UDP Notification Server listening on port 9091")

	// Buffer for incoming packets
	buffer := make([]byte, 1024)

	// Handle incoming packets
	for {
		n, clientAddr, err := conn.ReadFromUDP(buffer)
		if err != nil {
			log.Printf("Error reading UDP packet: %v", err)
			continue
		}

		// Process packet in a goroutine for concurrent handling
		go handlePacket(conn, clientAddr, string(buffer[:n]))
	}
}

// handlePacket processes incoming UDP packets
func handlePacket(conn *net.UDPConn, clientAddr *net.UDPAddr, payload string) {
	payload = strings.TrimSpace(payload)
	log.Printf("Received from %s: %s", clientAddr.String(), payload)

	switch {
	case payload == "SUBSCRIBE":
		handleSubscribe(clientAddr)
	case strings.HasPrefix(payload, "RELEASE:"):
		handleRelease(conn, payload)
	default:
		log.Printf("Unknown command from %s: %s", clientAddr.String(), payload)
	}
}

// handleSubscribe adds a subscriber to the list
func handleSubscribe(clientAddr *net.UDPAddr) {
	subsLock.Lock()
	defer subsLock.Unlock()

	// Check if address already exists
	for _, addr := range subscribers {
		if addr.String() == clientAddr.String() {
			log.Printf("Subscriber %s already exists", clientAddr.String())
			return
		}
	}

	// Add new subscriber
	subscribers = append(subscribers, *clientAddr)
	log.Printf("New subscriber added: %s (Total: %d)", clientAddr.String(), len(subscribers))
}

// handleRelease extracts manga name and broadcasts to all subscribers
func handleRelease(conn *net.UDPConn, payload string) {
	// Extract manga name after "RELEASE:"
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		log.Printf("Invalid RELEASE command format: %s", payload)
		return
	}

	mangaName := strings.TrimSpace(parts[1])
	if mangaName == "" {
		log.Printf("Manga name is empty in RELEASE command")
		return
	}

	// Create broadcast message
	message := fmt.Sprintf("New Chapter Released: %s", mangaName)

	log.Printf("Broadcasting release notification for: %s", mangaName)

	// Broadcast to all subscribers
	broadcastToSubscribers(conn, message)
}

// broadcastToSubscribers sends a message to all subscribers
func broadcastToSubscribers(conn *net.UDPConn, message string) {
	subsLock.RLock()
	// Create a copy of the subscribers list to avoid holding lock during writes
	subsCopy := make([]net.UDPAddr, len(subscribers))
	copy(subsCopy, subscribers)
	subsLock.RUnlock()

	if len(subsCopy) == 0 {
		log.Println("No subscribers to broadcast to")
		return
	}

	messageBytes := []byte(message)
	successCount := 0
	failedCount := 0

	for _, addr := range subsCopy {
		_, err := conn.WriteToUDP(messageBytes, &addr)
		if err != nil {
			log.Printf("Failed to send to subscriber %s: %v", addr.String(), err)
			failedCount++
		} else {
			successCount++
		}
	}

	log.Printf("Broadcast complete: %d successful, %d failed", successCount, failedCount)
}

