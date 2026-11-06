package main

import (
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dockerpanel/backend/pkg/storageprobe"
)

func main() {
	if len(os.Args) != 1 {
		os.Exit(2)
	}
	req, err := storageprobe.DecodeRequest(os.Stdin)
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(storageprobe.Result{Version: storageprobe.Version, State: "rejected", Reason: "invalid_request"})
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	result := storageprobe.Execute(ctx, req)
	data, err := json.Marshal(result)
	if err != nil || len(data) > storageprobe.MaxResultBytes {
		data, _ = json.Marshal(storageprobe.Result{Version: storageprobe.Version, Operation: req.Operation, SourceID: req.SourceID, State: "rejected", Reason: "result_limit"})
	}
	_, _ = os.Stdout.Write(append(data, '\n'))
}
