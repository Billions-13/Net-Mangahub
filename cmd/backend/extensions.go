package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"os"

	"mangahub/internal/admin"
	"mangahub/internal/auth"
	"mangahub/internal/config"
	"mangahub/internal/udp"
	ws "mangahub/internal/websocket"
	"mangahub/proto/mangapb"

	"github.com/gin-gonic/gin"
)

// registerMember2Extensions attaches WebSocket chat, UDP chapter alerts and
// the protected admin release route. It returns their shutdown function.
func registerMember2Extensions(
	router *gin.Engine,
	cfg config.Config,
	backendDB *sql.DB,
	catalog mangapb.CatalogServiceClient,
	authHandler *auth.Handler,
) (func(context.Context) error, error) {
	hub := ws.NewHub()

	var udpServer *udp.Server
	var notifier admin.Notifier // stays a nil interface when UDP is off
	if cfg.UDPAddr != "" {
		conn, err := net.ListenPacket("udp", cfg.UDPAddr)
		if err != nil {
			return nil, fmt.Errorf("listen UDP on %s: %w", cfg.UDPAddr, err)
		}
		udpServer, err = udp.NewServer(conn, udp.JWTValidator(backendDB, cfg.JWTSecret), 0)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		notifier = udpServer
	}

	// config.Load already copied .env into the process environment.
	release, err := admin.NewHandler(catalog, notifier, os.Getenv("ADMIN_TOKEN"), catalogTimeout)
	if err != nil {
		return nil, err
	}
	release.RegisterRoutes(router)
	router.GET("/ws", authHandler.RequireAuth(), hub.Handler(backendDB))

	if udpServer != nil {
		go func() {
			if err := udpServer.Serve(); err != nil {
				log.Printf("UDP server stopped: %v", err)
			}
		}()
		log.Printf("UDP notifications listening on %s", cfg.UDPAddr)
	}
	log.Print("WebSocket chat available at /ws")
	if !release.Enabled() {
		log.Print("Admin release disabled: set ADMIN_TOKEN (at least 16 characters)")
	}

	return func(ctx context.Context) error {
		var udpErr error
		if udpServer != nil {
			udpErr = udpServer.Close(ctx)
		}
		return errors.Join(udpErr, hub.Shutdown(ctx))
	}, nil
}
