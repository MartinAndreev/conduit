package main

import (
	"context"

	appcredentials "github.com/MartinAndreev/conduit/internal/app/credentials"
	"github.com/MartinAndreev/conduit/internal/remote"
)

type keychainTunnelSecrets struct {
	creds *appcredentials.Service
}

func (k keychainTunnelSecrets) GetTunnelToken(ctx context.Context) (string, error) {
	if k.creds == nil {
		return "", nil
	}
	res, err := k.creds.ResolveSecret(ctx, remote.CloudflareTunnelCredKey)
	if err != nil {
		return "", err
	}
	return res.Secret, nil
}

func (k keychainTunnelSecrets) SetTunnelToken(ctx context.Context, token string) error {
	if k.creds == nil {
		return nil
	}
	_, err := k.creds.SaveToken(ctx, remote.CloudflareTunnelCredKey, "Cloudflare Named Tunnel", token)
	return err
}

func (k keychainTunnelSecrets) DeleteTunnelToken(ctx context.Context) error {
	if k.creds == nil {
		return nil
	}
	_, err := k.creds.DeleteToken(ctx, remote.CloudflareTunnelCredKey)
	return err
}
