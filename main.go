package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"boot.dev/linko/internal/store"
	pkgerr "github.com/pkg/errors"
)

type stackTracer interface {
	error
	StackTrace() pkgerr.StackTrace
}

func main() {

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	httpPort := flag.Int("port", 8899, "port to listen on")
	dataDir := flag.String("data", "./data", "directory to store data")
	flag.Parse()

	status := run(ctx, cancel, *httpPort, *dataDir)
	cancel()
	os.Exit(status)
}

type closeFunc func() error

func initializeLogger(key string) (*slog.Logger, closeFunc) {
	logFile, ok := os.LookupEnv(key)
	var logger *slog.Logger
	if ok {
		file, err := os.OpenFile(logFile, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)

		if err != nil {
			return logger, func() error { return err }
		}

		bufferedFile := bufio.NewWriterSize(file, 8192)

		debugHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: replaceAttr})
		infoHandler := slog.NewJSONHandler(bufferedFile, &slog.HandlerOptions{Level: slog.LevelInfo, ReplaceAttr: replaceAttr})
		// multiWriter := io.MultiWriter(os.Stderr, bufferedFile)
		// logger = log.New(multiWriter, "", log.LstdFlags)
		// logger = slog.New(slog.NewTextHandler(multiWriter, nil))
		logger = slog.New(slog.NewMultiHandler(debugHandler, infoHandler))
		cleanup := func() error {
			bufferedFile.Flush()
			err := file.Close()
			if err != nil {
				return err
			}

			return nil
		}
		return logger, cleanup
	} else {
		// logger = log.New(os.Stderr, "", log.Lshortfile)
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
			ReplaceAttr: replaceAttr}))
		cleanup := func() error {
			return nil
		}
		return logger, cleanup
	}
}

func replaceAttr(groups []string, a slog.Attr) slog.Attr {
	if a.Key == "error" {
		err, _ := a.Value.Any().(error)
		if stackErr, ok := errors.AsType[stackTracer](err); ok {
			return slog.GroupAttrs("error", slog.Attr{
				Key:   "message",
				Value: slog.StringValue(stackErr.Error()),
			}, slog.Attr{
				Key:   "stack_trace",
				Value: slog.StringValue(fmt.Sprintf("%+v", stackErr.StackTrace())),
			})
		}
		// return a
	}
	return a
}

func run(ctx context.Context, cancel context.CancelFunc, httpPort int, dataDir string) int {
	// f, err := os.OpenFile("linko.access.log", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	// if err != nil {
	// 	fmt.Println("Access log failed to open")
	// }

	// accessLogger := log.New(f, "INFO:", log.Lshortfile)
	// standardLogger := log.New(os.Stderr, "DEBUG:", log.Lshortfile)
	key := "LINKO_LOG_FILE"
	logger, cleanup := initializeLogger(key)
	defer cleanup()
	st, err := store.New(dataDir, *logger)

	if err != nil {
		logger.Error(fmt.Sprintf("failed to create store: %v", err))
		return 1
	}
	s := newServer(*st, httpPort, cancel, *logger)
	var serverErr error
	go func() {
		logger.Debug(fmt.Sprintf("Linko is running on http://localhost:%d", httpPort))
		serverErr = s.start()

	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	logger.Debug(fmt.Sprintf("Linko is shutting down"))
	defer cancel()

	if err := s.shutdown(shutdownCtx); err != nil {
		logger.Error(fmt.Sprintf("failed to shutdown server: %v", err))
		return 1
	}
	if serverErr != nil {
		logger.Error(fmt.Sprintf("server error: %v", serverErr))
		return 1
	}
	return 0
}
