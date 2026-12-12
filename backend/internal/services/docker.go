package services

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/docker/go-connections/nat"
)

type ImagePreset struct {
	Image       string `json:"image"`
	Label       string `json:"label"`
	Description string `json:"description"`
	InternalPort string `json:"internal_port"`
	NeedsWebCaps bool  `json:"-"`
}

var AllowedPresets = []ImagePreset{
	{
		Image:        "traefik/whoami",
		Label:        "Traefik Whoami",
		Description:  "Tiny Go HTTP server printing container hostname, IP & request headers (~7MB)",
		InternalPort: "80",
		NeedsWebCaps: false,
	},
	{
		Image:        "nginx:alpine",
		Label:        "Nginx Alpine",
		Description:  "Lightweight Nginx web server (~45MB)",
		InternalPort: "80",
		NeedsWebCaps: true,
	},
	{
		Image:        "httpd:alpine",
		Label:        "Apache HTTPd Alpine",
		Description:  "Lightweight Apache HTTP server (~60MB)",
		InternalPort: "80",
		NeedsWebCaps: true,
	},
}

func FindPreset(img string) (ImagePreset, bool) {
	img = strings.TrimSpace(img)
	for _, p := range AllowedPresets {
		if p.Image == img {
			return p, true
		}
	}
	return ImagePreset{}, false
}

type DockerService struct {
	cli *client.Client
}

type DeployResult struct {
	DockerID string
	HostPort int
}

func NewDockerService() (*DockerService, error) {
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		return nil, fmt.Errorf("init docker client: %w", err)
	}
	return &DockerService{cli: cli}, nil
}

func (s *DockerService) Ping(ctx context.Context) error {
	_, err := s.cli.Ping(ctx)
	return err
}

func (s *DockerService) Close() error {
	return s.cli.Close()
}

func (s *DockerService) DeployPreset(ctx context.Context, userID, containerName string, preset ImagePreset) (*DeployResult, error) {
	// Ensure image exists locally (pull if missing)
	if _, err := s.cli.ImageInspect(ctx, preset.Image); err != nil {
		rc, pullErr := s.cli.ImagePull(ctx, preset.Image, image.PullOptions{})
		if pullErr != nil {
			return nil, fmt.Errorf("pull image %s: %w", preset.Image, pullErr)
		}
		_, _ = io.Copy(io.Discard, rc)
		_ = rc.Close()
	}

	portKey, err := nat.NewPort("tcp", preset.InternalPort)
	if err != nil {
		return nil, fmt.Errorf("parse container port: %w", err)
	}

	pidsLimit := int64(64)
	capAdd := []string{}
	if preset.NeedsWebCaps {
		capAdd = []string{"CHOWN", "SETGID", "SETUID", "NET_BIND_SERVICE"}
	}

	cfg := &container.Config{
		Image: preset.Image,
		ExposedPorts: nat.PortSet{
			portKey: struct{}{},
		},
		Labels: map[string]string{
			"managed-by": "mini-sumopod",
			"owner-id":   userID,
		},
	}

	hostCfg := &container.HostConfig{
		PortBindings: nat.PortMap{
			portKey: []nat.PortBinding{
				{
					HostIP:   "127.0.0.1",
					HostPort: "0", // let Docker pick an available ephemeral port
				},
			},
		},
		Resources: container.Resources{
			Memory:     128 * 1024 * 1024, // 128 MB
			MemorySwap: 128 * 1024 * 1024, // no swap beyond memory cap
			NanoCPUs:   500_000_000,       // 0.5 vCPU
			PidsLimit:  &pidsLimit,        // fork-bomb protection
		},
		CapDrop:     []string{"ALL"},
		CapAdd:      capAdd,
		SecurityOpt: []string{"no-new-privileges:true"},
		RestartPolicy: container.RestartPolicy{
			Name: container.RestartPolicyMode("no"),
		},
	}

	created, err := s.cli.ContainerCreate(ctx, cfg, hostCfg, nil, nil, containerName)
	if err != nil {
		return nil, fmt.Errorf("create container: %w", err)
	}

	if err := s.cli.ContainerStart(ctx, created.ID, container.StartOptions{}); err != nil {
		_ = s.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return nil, fmt.Errorf("start container: %w", err)
	}

	info, err := s.cli.ContainerInspect(ctx, created.ID)
	if err != nil {
		_ = s.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return nil, fmt.Errorf("inspect container: %w", err)
	}

	bindings := info.NetworkSettings.Ports[portKey]
	if len(bindings) == 0 || bindings[0].HostPort == "" {
		_ = s.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return nil, fmt.Errorf("docker did not assign a host port")
	}

	hostPort, err := strconv.Atoi(bindings[0].HostPort)
	if err != nil {
		_ = s.cli.ContainerRemove(ctx, created.ID, container.RemoveOptions{Force: true})
		return nil, fmt.Errorf("invalid host port %q: %w", bindings[0].HostPort, err)
	}

	return &DeployResult{
		DockerID: created.ID,
		HostPort: hostPort,
	}, nil
}

func (s *DockerService) Start(ctx context.Context, dockerID string) (int, error) {
	if err := s.cli.ContainerStart(ctx, dockerID, container.StartOptions{}); err != nil {
		return 0, err
	}
	info, err := s.cli.ContainerInspect(ctx, dockerID)
	if err != nil {
		return 0, err
	}
	for _, bindings := range info.NetworkSettings.Ports {
		if len(bindings) > 0 && bindings[0].HostPort != "" {
			if p, err := strconv.Atoi(bindings[0].HostPort); err == nil {
				return p, nil
			}
		}
	}
	return 0, nil
}

func (s *DockerService) Stop(ctx context.Context, dockerID string) error {
	timeout := 5
	return s.cli.ContainerStop(ctx, dockerID, container.StopOptions{Timeout: &timeout})
}

func (s *DockerService) Delete(ctx context.Context, dockerID string) error {
	return s.cli.ContainerRemove(ctx, dockerID, container.RemoveOptions{
		Force:         true,
		RemoveVolumes: true,
	})
}

func (s *DockerService) InspectState(ctx context.Context, dockerID string) (string, error) {
	info, err := s.cli.ContainerInspect(ctx, dockerID)
	if err != nil {
		return "", err
	}
	if info.State != nil && info.State.Running {
		return "RUNNING", nil
	}
	return "STOPPED", nil
}
