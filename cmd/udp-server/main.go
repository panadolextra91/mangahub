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
	addr, err := net.ResolveUDPAddr("udp", ":9091")
	if err != nil {
		log.Fatalf("Failed to resolve UDP address: %v", err)
	}

	conn, err := net.ListenUDP("udp", addr)
	if err != nil {
		log.Fatalf("Failed to listen on UDP port 9091: %v", err)
	}
	defer conn.Close()

	log.Printf("UDP Notification Server listening on port 9091")

	buffer := make([]byte, 1024)

	for {
		n, clientAddr, err := conn.ReadFromUDP(buffer)
		if err != nil {
			log.Printf("Error reading UDP packet: %v", err)
			continue
		}

		go handlePacket(conn, clientAddr, string(buffer[:n]))
	}
}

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

func handleSubscribe(clientAddr *net.UDPAddr) {
	subsLock.Lock()
	defer subsLock.Unlock()

	for _, addr := range subscribers {
		if addr.String() == clientAddr.String() {
			log.Printf("Subscriber %s already exists", clientAddr.String())
			return
		}
	}

	subscribers = append(subscribers, *clientAddr)
	log.Printf("New subscriber added: %s (Total: %d)", clientAddr.String(), len(subscribers))
}

func handleRelease(conn *net.UDPConn, payload string) {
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

	message := fmt.Sprintf("New Chapter Released: %s", mangaName)

	log.Printf("Broadcasting release notification for: %s", mangaName)

	broadcastToSubscribers(conn, message)
}

func broadcastToSubscribers(conn *net.UDPConn, message string) {
	subsLock.RLock()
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

