package fake

import "net/http"

// serveUpload stands in for TrueNAS's /_upload endpoint (filesystem.put).
func (s *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "upload is not supported by the stand-in TrueNAS yet", http.StatusNotImplemented)
}
