package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"

	"online_mermaid/internal/auth"
	"online_mermaid/internal/config"
	"online_mermaid/internal/db"
	"online_mermaid/internal/server"
	"online_mermaid/internal/webui"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(config.FormattedVersion())
			return
		case "hash-password":
			fmt.Fprint(os.Stderr, "Password: ")
			if err := hashPassword(os.Stdin, os.Stdout); err != nil {
				fmt.Fprintln(os.Stderr, "hash password:", err)
				os.Exit(1)
			}
			return
		}
	}

	if err := runServer(os.Args[1:]); err != nil {
		if errors.Is(err, config.ErrVersionRequested) {
			fmt.Println(config.FormattedVersion())
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runServer(args []string) error {
	cfg, err := config.Parse(args)
	if err != nil {
		return err
	}

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		return fmt.Errorf("database error: %w", err)
	}
	defer database.Close()

	if err := database.EnsureDefaultDiagram(context.Background()); err != nil {
		slog.Warn("ensure default diagram error", "error", err)
	}

	passwordHash := cfg.PasswordHash
	mustChangePassword := false
	if !cfg.HasExplicitPasswordHash {
		authState, err := database.EnsureAdminAuth(context.Background(), config.DefaultAdminPassword)
		if err != nil {
			return fmt.Errorf("admin auth error: %w", err)
		}
		passwordHash = authState.PasswordHash
		mustChangePassword = authState.MustChangePassword
		if authState.Seeded || authState.MustChangePassword {
			slog.Warn("================================================================")
			slog.Warn("⚠️  当前管理员账号正在使用默认初始密码，请首次登录后立即修改！")
			slog.Warn("    用户名: " + cfg.Username)
			slog.Warn("    在修改默认密码前，系统将拦截所有业务操作。")
			slog.Warn("================================================================")
		}
	}

	assets, err := webui.Dist()
	if err != nil {
		return fmt.Errorf("frontend assets error: %w", err)
	}

	sessions := auth.NewStore(cfg.SessionTTL, cfg.SecureCookie)
	authHandler := auth.NewHandler(
		cfg.Username,
		passwordHash,
		sessions,
		auth.NewLoginLimiter(10, time.Minute),
		auth.WithMustChangePassword(mustChangePassword),
		auth.WithExplicitPassword(cfg.HasExplicitPasswordHash),
		auth.WithPasswordSaver(database.SaveAdminPassword),
		auth.WithChangePasswordLimiter(auth.NewLoginLimiter(20, time.Minute)),
	)

	app := server.New(server.Config{
		Addr:         cfg.Addr,
		SecureCookie: cfg.SecureCookie,
		Auth:         authHandler,
		Sessions:     sessions,
		DB:           database,
		Assets:       assets,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go sessions.RunCleanup(ctx)

	httpServer := app.HTTPServer()
	serveErr := make(chan error, 1)
	go func() {
		slog.Info("online mermaid starting", "version", config.Version, "commit", config.GitCommit, "addr", cfg.Addr, "db", cfg.DBPath, "admin_user", cfg.Username)
		serveErr <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		stop()
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("online mermaid stopped unexpectedly", "error", err)
			return err
		}
		slog.Info("online mermaid stopped")
		return nil
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
	}
	<-serveErr
	slog.Info("online mermaid stopped")
	return nil
}

func hashPassword(input io.Reader, output io.Writer) error {
	var password string
	if file, ok := input.(*os.File); ok && term.IsTerminal(int(file.Fd())) {
		// Interactive terminal: disable echo so the password is not displayed
		// or captured by terminal logs / screen-sharing tools.
		raw, err := term.ReadPassword(int(file.Fd()))
		fmt.Fprintln(os.Stderr) // newline after hidden input
		if err != nil {
			return fmt.Errorf("read password: %w", err)
		}
		password = string(raw)
	} else {
		// Piped / redirected input (e.g. echo 'pw' | online-mermaid hash-password)
		scanner := bufio.NewScanner(input)
		scanner.Buffer(make([]byte, 1024), 64<<10)
		if !scanner.Scan() {
			if err := scanner.Err(); err != nil {
				return err
			}
			return errors.New("no password provided")
		}
		password = strings.TrimSuffix(scanner.Text(), "\r")
	}
	if password == "" {
		return errors.New("password cannot be empty")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(output, string(hash))
	return err
}
