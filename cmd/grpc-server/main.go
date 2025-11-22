package main

import (
	"log"
	"net"
	"os"

	"mangahub/internal/database"
	grpcserver "mangahub/internal/grpc"
	"mangahub/pkg/proto"

	"google.golang.org/grpc"
)

func main() {
	// Connect to SQLite database
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "mangahub.db"
	}

	db, err := database.InitDB(dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	// Create TCP listener on port 9092
	port := "9092"
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen on port %s: %v", port, err)
	}

	// Create new gRPC server
	grpcServer := grpc.NewServer()

	// Create and register MangaServer
	mangaServer := grpcserver.NewMangaServer(db)
	proto.RegisterMangaServiceServer(grpcServer, mangaServer)

	log.Printf("gRPC MangaService server listening on port %s", port)

	// Serve the listener
	if err := grpcServer.Serve(listener); err != nil {
		log.Fatalf("Failed to serve gRPC server: %v", err)
	}
}

