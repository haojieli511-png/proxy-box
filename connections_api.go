package main

import (
	"context"
	"net/http"
	"time"
)

func (a *appRuntime) handleConnections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	mc, err := a.controller()
	if err != nil {
		writeUserErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	snap, err := mc.Connections(ctx)
	if err != nil {
		writeUserErr(w, err)
		return
	}
	if r.URL.Query().Get("summary") == "1" {
		writeJSON(w, 200, map[string]any{"uploadTotal": snap.UploadTotal, "downloadTotal": snap.DownloadTotal, "count": len(snap.Connections)})
		return
	}
	writeJSON(w, 200, snap)
}
