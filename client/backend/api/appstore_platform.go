package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"dockerpanel/backend/pkg/containerplatform"
	"dockerpanel/backend/pkg/database"
	"dockerpanel/backend/pkg/deployment"
	"dockerpanel/backend/pkg/docker"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

// Read the selected Engine, never the CPU running the Controller container.
var appStoreTargetPlatform = func(ctx context.Context, environmentID string) string {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if environmentID != "" && environmentID != database.LocalEnvironmentID {
		return containerplatform.Normalize(appStoreRemotePlatform(ctx, environmentID))
	}
	cli, err := docker.NewDockerClientWithContext(ctx)
	if err != nil {
		return ""
	}
	defer cli.Close()
	version, err := cli.ServerVersion(ctx)
	if err != nil {
		return ""
	}
	if version.Os != "" && version.Os != "linux" {
		return version.Os + "/" + containerplatform.Normalize(version.Arch)
	}
	return containerplatform.Normalize(version.Arch)
}

func getAppStorePlatform(c *gin.Context) {
	environmentID, valid := requestEnvironmentScope(c)
	if !valid {
		return
	}
	architecture := appStoreTargetPlatform(c.Request.Context(), environmentID)
	c.JSON(http.StatusOK, gin.H{"architecture": architecture, "known": architecture != ""})
}

func appStoreProfiles(dotenv string) []string {
	return deployment.ComposeProfilesFromDotenv(dotenv)
}

func validateAppStorePlatform(target string, app *App, compose string, activeProfiles ...string) error {
	if app != nil && containerplatform.Compatibility(target, app.Architectures) == "unsupported" {
		return fmt.Errorf("应用支持 %s，目标 Docker 架构为 %s", strings.Join(app.Architectures, "、"), target)
	}
	var document struct {
		Services map[string]struct {
			Platform string   `yaml:"platform"`
			Profiles []string `yaml:"profiles"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(compose), &document) == nil {
		for name, service := range document.Services {
			if !deployment.ComposeServiceEnabled(service.Profiles, activeProfiles) {
				continue
			}
			if service.Platform != "" && containerplatform.Compatibility(target, []string{service.Platform}) == "unsupported" {
				return fmt.Errorf("服务 %s 要求 %s，目标 Docker 架构为 %s", name, service.Platform, target)
			}
		}
	}
	return nil
}
