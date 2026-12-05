package main

import "context"

func (p *musicBrainzProvider) StartMetadataProvider(ctx context.Context) error { return ctx.Err() }

func (p *musicBrainzProvider) CloseMetadataProvider() error {
	// A package command now waits for, or is refused after, the stop.
	p.slot.mu.Lock()
	p.slot.closed = true
	p.slot.mu.Unlock()
	// Operations still running are cancelled and refused at their commit.
	p.state.stop()
	// Music's executable calls belong to the shared recognition runtime, which
	// the catalogue cancels before closing any provider. Release idle HTTP pools.
	p.client.CloseIdleConnections()
	return nil
}
