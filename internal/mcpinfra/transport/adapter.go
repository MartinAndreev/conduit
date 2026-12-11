package transport

import (
	"net"
	"time"

	appmcp "github.com/MartinAndreev/conduit/internal/app/mcp"
)

// Adapter adapts this OS transport package to internal/app/mcp's consumer-side
// Transport port so the application layer stays decoupled from infrastructure.
type Adapter struct{}

func (Adapter) OpenOwnerRoot(dataDir string) (appmcp.OwnerRoot, error) {
	root, err := NewOwnerRoot(dataDir)
	if err != nil {
		return nil, err
	}
	return ownerRootAdapter{root: root}, nil
}

func (Adapter) PeerIdentity(conn net.Conn) (appmcp.PeerCredentials, error) {
	creds, err := PeerIdentity(conn)
	if err != nil {
		return appmcp.PeerCredentials{}, err
	}
	return appmcp.PeerCredentials{
		UIDVerified: creds.UIDVerified,
		UID:         creds.UID,
		PIDVerified: creds.PIDVerified,
		PID:         creds.PID,
	}, nil
}

func (Adapter) ProcessStartTime(pid int) (int64, bool) {
	return ProcessStartTime(pid)
}

func (Adapter) IsDescendantOf(pid, ancestorPID int, expectedAncestorStart int64) bool {
	return IsDescendantOf(pid, ancestorPID, expectedAncestorStart)
}

func (Adapter) ReadAuthRequest(conn net.Conn, timeout time.Duration) (appmcp.AuthRequest, error) {
	req, err := ReadAuthRequest(conn, timeout)
	if err != nil {
		return appmcp.AuthRequest{}, err
	}
	return appmcp.AuthRequest{Token: req.Token}, nil
}

func (Adapter) WriteAuthResponse(conn net.Conn, resp appmcp.AuthResponse, timeout time.Duration) error {
	return WriteAuthResponse(conn, AuthResponse{
		OK:      resp.OK,
		Code:    resp.Code,
		Message: resp.Message,
	}, timeout)
}

type ownerRootAdapter struct {
	root *OwnerRoot
}

func (a ownerRootAdapter) BaseRoot() string { return a.root.BaseRoot }
func (a ownerRootAdapter) OwnerDir() string { return a.root.OwnerDir }
func (a ownerRootAdapter) Close() error     { return a.root.Close() }

func (a ownerRootAdapter) OpenSessionEndpoint(shortID string) (appmcp.SessionEndpoint, error) {
	ep, err := a.root.OpenSessionEndpoint(shortID)
	if err != nil {
		return nil, err
	}
	return sessionEndpointAdapter{ep: ep}, nil
}

type sessionEndpointAdapter struct {
	ep *SessionEndpoint
}

func (a sessionEndpointAdapter) SessionDir() string     { return a.ep.SessionDir }
func (a sessionEndpointAdapter) SocketPath() string     { return a.ep.SocketPath }
func (a sessionEndpointAdapter) Listener() net.Listener { return a.ep.Listener }
func (a sessionEndpointAdapter) WriteSessionFile(name string, data []byte) (string, error) {
	return a.ep.WriteSessionFile(name, data)
}
func (a sessionEndpointAdapter) Close() error { return a.ep.Close() }

var _ appmcp.Transport = Adapter{}
