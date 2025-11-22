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
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "mangahub.db"
	}

	db, err := database.InitDB(dbPath)
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	port := "9092"
	listener, err := net.Listen("tcp", ":"+port)
	if err != nil {
		log.Fatalf("Failed to listen on port %s: %v", port, err)
	}

	grpcServer := grpc.NewServer()

	mangaServer := grpcserver.NewMangaServer(db)
	proto.RegisterMangaServiceServer(grpcServer, mangaServer)

	log.Printf("gRPC MangaService server listening on port %s", port)

	if err := grpcServer.Serve(listener); err != nil {
		log.Fatalf("Failed to serve gRPC server: %v", err)
	}
}

