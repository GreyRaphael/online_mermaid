package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"online_mermaid/internal/auth"
	"online_mermaid/internal/config"
	"online_mermaid/internal/db"
	"online_mermaid/internal/server"
	"online_mermaid/internal/webui"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(config.FormattedVersion())
		return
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

	authState, err := database.EnsureAdminAuth(context.Background(), config.DefaultAdminPassword)
	if err != nil {
		return fmt.Errorf("admin auth error: %w", err)
	}
	if authState.Seeded || authState.MustChangePassword {
		slog.Warn("================================================================")
		slog.Warn("⚠️  当前管理员账号正在使用默认初始密码，请首次登录后立即修改！")
		slog.Warn("    用户名: " + cfg.Username)
		slog.Warn("    在修改默认密码前，系统将拦截所有业务操作。")
		slog.Warn("================================================================")
	}

	assets, err := webui.Dist()
	if err != nil {
		return fmt.Errorf("frontend assets error: %w", err)
	}

	sessions := auth.NewStore(cfg.SessionTTL, cfg.SecureCookie)
	authHandler := auth.NewHandler(
		cfg.Username,
		authState.PasswordHash,
		sessions,
		auth.NewLoginLimiter(10, time.Minute),
		auth.WithMustChangePassword(authState.MustChangePassword),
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
