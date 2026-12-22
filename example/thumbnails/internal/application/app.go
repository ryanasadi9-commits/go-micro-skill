package application

import (
	"context"

	"github.com/yourorg/common/httpserver"
	"github.com/yourorg/thumbnails/configs"
	"github.com/yourorg/thumbnails/internal/adapter/inbound/httpapi"
	"github.com/yourorg/thumbnails/internal/service"
)

type App struct {
	server *httpserver.Server
}

func New() (*App, error) {
	cfg, err := configs.Load()
	if err != nil {
		return nil, err
	}
	thumbnails := service.NewThumbnailService(cfg.Work.MaxJobs, cfg.Work.MaxWait)
	return &App{server: httpapi.NewServer(cfg.HTTP, cfg.Shutdown, thumbnails)}, nil
}

func (a *App) Run(ctx context.Context) error {
	return a.server.Run(ctx)
}
