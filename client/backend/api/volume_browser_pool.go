package api

// Public Full/Community: bounded idle helpers contain no panel credentials.
// Each lease receives a new public session ID; the helper path stays private.
import (
	"context"
	"time"

	"dockerpanel/backend/pkg/docker"
)

const volumeBrowserIdleTTL = 90 * time.Second
const volumeBrowserIdleLimit = 2

// Protected by volumeBrowseMu alongside active and starting sessions.
var volumeBrowseIdle = map[string]*volumeBrowseSession{}

func volumeBrowserHelperPrefix(s *volumeBrowseSession) string {
	id := s.HelperSessionID
	if id == "" {
		id = s.ID
	}
	return volumeBrowserPrefix(id)
}

func retainIdleVolumeBrowser(s *volumeBrowseSession) bool {
	volumeBrowseMu.Lock()
	defer volumeBrowseMu.Unlock()
	return retainIdleVolumeBrowserLocked(s)
}

func retainIdleVolumeBrowserLocked(s *volumeBrowseSession) bool {
	if s == nil || s.Provider != "dufs" || s.Requests != 0 || s.ImageID == "" || s.HelperKey == "" || s.ContainerID == "" {
		return false
	}
	if len(volumeBrowseIdle) >= volumeBrowserIdleLimit {
		return false
	}
	s.LastSeen = time.Now()
	volumeBrowseIdle[s.ContainerID] = s
	return true
}

func reuseIdleVolumeBrowser(ctx context.Context, cli *docker.Client, access *volumeBrowseSession) (bool, func()) {
	noop := func() {}
	if access.Provider != "dufs" || access.ImageID == "" {
		return false, noop
	}
	var previous *volumeBrowseSession
	volumeBrowseMu.Lock()
	for id, item := range volumeBrowseIdle {
		if item.VolumeName == access.VolumeName && item.ReadOnly == access.ReadOnly && item.ImageID == access.ImageID && time.Since(item.LastSeen) < volumeBrowserIdleTTL {
			previous = item
			delete(volumeBrowseIdle, id)
			break
		}
	}
	if previous == nil {
		volumeBrowseMu.Unlock()
		return false, noop
	}
	helperID := previous.HelperSessionID
	if helperID == "" {
		helperID = previous.ID
	}
	volumeBrowseStarting[helperID] = struct{}{}
	volumeBrowseMu.Unlock()
	release := func() {
		volumeBrowseMu.Lock()
		delete(volumeBrowseStarting, helperID)
		volumeBrowseMu.Unlock()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	ins, err := cli.ContainerInspect(probeCtx, previous.ContainerID)
	valid := err == nil && ins.ContainerJSONBase != nil && ins.State != nil && ins.State.Running && ins.Image == access.ImageID && ins.Config != nil &&
		ins.Config.Labels["tradis.role"] == "volume-browser" && ins.Config.Labels["tradis.session"] == helperID && pickContainerHost(ins) == previous.TargetHost &&
		len(ins.Mounts) == 1 && ins.Mounts[0].Name == access.VolumeName && ins.Mounts[0].Destination == "/srv" && ins.Mounts[0].RW != access.ReadOnly
	if valid {
		err = waitForVolumeBrowserReady(probeCtx, cli, previous.ContainerID, previous.TargetHost, previous)
	}
	cancel()
	if err != nil || !valid {
		// Once unreserved, the orphan reaper removes failed idle helpers. Startup
		// can proceed without waiting on an unresponsive container's removal.
		release()
		return false, noop
	}
	access.ContainerID, access.TargetHost = previous.ContainerID, previous.TargetHost
	access.HelperKey, access.HelperSessionID = previous.HelperKey, helperID
	return true, release
}
