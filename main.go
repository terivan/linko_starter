package main

import (
	"bufio"
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"boot.dev/linko/internal/store"
)

// var logger = log.New(os.Stderr, "DEBUG: ", log.LstdFlags)

func main() {

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	httpPort := flag.Int("port", 8899, "port to listen on")
	dataDir := flag.String("data", "./data", "directory to store data")
	flag.Parse()

	status := run(ctx, cancel, *httpPort, *dataDir)
	cancel()
	os.Exit(status)
}

func initializeLogger(key string) *log.Logger {
	logFile, ok := os.LookupEnv(key)
	var logger *log.Logger
	if ok {
		file, err := os.OpenFile(logFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
		bufferedFile := bufio.NewWriterSize(file, 8192)
		if err != nil {
			log.Fatalf("failed to open log file: %v", err)
		}
		multiWriter := io.MultiWriter(os.Stderr, bufferedFile)
		logger = log.New(multiWriter, "", log.LstdFlags)
	} else {
		logger = log.New(os.Stderr, "", log.Lshortfile)
	}

	return logger
}
func run(ctx context.Context, cancel context.CancelFunc, httpPort int, dataDir string) int {
	// f, err := os.OpenFile("linko.access.log", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	// if err != nil {
	// 	fmt.Println("Access log failed to open")
	// }

	// accessLogger := log.New(f, "INFO:", log.Lshortfile)
	// standardLogger := log.New(os.Stderr, "DEBUG:", log.Lshortfile)
	key := "LINKO_LOG_FILE"
	logger := initializeLogger(key)

	st, err := store.New(dataDir, *logger)

	if err != nil {
		logger.Printf("failed to create store: %v", err)
		return 1
	}
	s := newServer(*st, httpPort, cancel, *logger)
	var serverErr error
	go func() {
		serverErr = s.start()
		logger.Printf("Linko is running on http://localhost:%d", httpPort)
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	logger.Printf("Linko is shutting down")
	defer cancel()

	if err := s.shutdown(shutdownCtx); err != nil {
		logger.Printf("failed to shutdown server: %v", err)
		return 1
	}
	if serverErr != nil {
		logger.Printf("server error: %v", serverErr)
		return 1
	}
	return 0
}
