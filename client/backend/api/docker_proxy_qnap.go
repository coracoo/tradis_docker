package api

// Public: QNAP adaptation for the existing local Docker settings endpoint.
import (
	"context"
	"errors"
	"net/http"
	"time"

	"dockerpanel/backend/pkg/docker"
	"dockerpanel/backend/pkg/dockerproxy"
	"github.com/gin-gonic/gin"
)

var readQNAPDockerProxy = func(ctx context.Context) (*dockerproxy.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return nil, dockerproxy.ErrDetection
	}
	defer cli.Close()
	return (&dockerproxy.Service{Docker: cli.Client, SelfContainerID: detectSelfContainerID()}).Read(ctx)
}

var writeQNAPDockerProxy = func(ctx context.Context, desired dockerproxy.Settings) (*dockerproxy.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return nil, dockerproxy.ErrDetection
	}
	defer cli.Close()
	return (&dockerproxy.Service{Docker: cli.Client, SelfContainerID: detectSelfContainerID()}).Update(ctx, desired)
}

func respondDockerProxyError(c *gin.Context, err error) {
	status, message := http.StatusServiceUnavailable, dockerproxy.ErrUnavailable.Error()
	switch {
	case errors.Is(err, dockerproxy.ErrDetection):
		message = dockerproxy.ErrDetection.Error()
	case errors.Is(err, dockerproxy.ErrConflict):
		status, message = http.StatusConflict, dockerproxy.ErrConflict.Error()
	case errors.Is(err, dockerproxy.ErrInvalid):
		status, message = http.StatusBadRequest, dockerproxy.ErrInvalid.Error()
	case errors.Is(err, dockerproxy.ErrUnsupported):
		status, message = http.StatusUnprocessableEntity, dockerproxy.ErrUnsupported.Error()
	case errors.Is(err, dockerproxy.ErrOverride):
		status, message = http.StatusConflict, dockerproxy.ErrOverride.Error()
	case errors.Is(err, dockerproxy.ErrPlatform):
		status, message = http.StatusNotImplemented, dockerproxy.ErrPlatform.Error()
	}
	respondError(c, status, message, nil)
}
