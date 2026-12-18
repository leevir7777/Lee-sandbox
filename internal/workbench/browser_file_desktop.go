package workbench

import (
	"net/http"

	"github.com/leevir7777/Lee-sandbox/internal/desktopclient"
)

func (s *Server) savedBrowserDownloads(w http.ResponseWriter, r *http.Request) {
	desktopclient.ServeSavedDownloads(w, s.profile)
}
