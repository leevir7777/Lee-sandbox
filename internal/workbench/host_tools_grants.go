package workbench

import (
	"path/filepath"

	"github.com/leevir7777/Lee-sandbox/internal/desktopclient"
)

func (s *Server) hostGrantStore() *desktopclient.HostGrants {
	s.hostGrantsOnce.Do(func() { s.hostGrants = &desktopclient.HostGrants{Path: filepath.Join(s.profile, "host-grants.json")} })
	return s.hostGrants
}
