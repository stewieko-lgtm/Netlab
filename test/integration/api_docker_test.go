//go:build integration && docker

package integration

import "testing"

func TestAPIDockerPCRouterPC(t *testing.T) {
	m, r, img := newDockerLabManager(t)
	apiScenario(t, m, r, "apidk-a", img)
}
