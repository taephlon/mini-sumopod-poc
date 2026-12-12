#!/usr/bin/env bash
set -euo pipefail

# Cleanly reverts everything installed by scripts/setup-env.sh:
#   - Stops & removes all Docker containers, images, volumes, networks
#   - Stops & disables docker / containerd services
#   - Removes user from docker group (if added by setup-env.sh)
#   - Purges apt packages that were NOT pre-installed + apt autoremove --purge
#   - Removes /var/lib/docker, /var/lib/containerd, /etc/docker
#   - Removes /usr/local/bin/cloudflared (if installed by setup-env.sh)
#   - Removes ~/go cache (if it did not exist beforehand)

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
MANIFEST="$REPO_DIR/.setup-manifest"
CLOUDFLARED_BIN="/usr/local/bin/cloudflared"

AUTO_YES=0
if [[ "${1:-}" == "--yes" || "${1:-}" == "-y" ]]; then
  AUTO_YES=1
fi

if [[ "$(id -u)" -eq 0 ]]; then
  echo "Please run this script as your normal user (not root). It will prompt for sudo when needed."
  exit 1
fi

# Defaults if manifest is missing (assume all were installed for this PoC)
TARGET_USER="$USER"
PREINSTALLED_golang_go=0
PREINSTALLED_docker_io=0
PREINSTALLED_docker_compose=0
PREINSTALLED_cloudflared=0
PREEXISTING_DOCKER_GROUP_MEMBER=0
PREEXISTING_HOME_GO=0

if [[ -f "$MANIFEST" ]]; then
  # shellcheck disable=SC1090
  source "$MANIFEST"
  echo "==> Loaded baseline manifest from $MANIFEST"
else
  echo "==> No $MANIFEST found; assuming golang-go, docker.io, docker-compose, and cloudflared were all installed by setup."
fi

echo ""
echo "This will revert the Sumopod PoC environment:"
[[ "$PREINSTALLED_docker_io" -eq 0 ]] && echo "  - Stop & wipe ALL Docker containers/images/volumes/networks and purge docker.io + containerd"
[[ "$PREINSTALLED_docker_compose" -eq 0 ]] && echo "  - Purge docker-compose"
[[ "$PREINSTALLED_golang_go" -eq 0 ]] && echo "  - Purge golang-go"
[[ "$PREINSTALLED_cloudflared" -eq 0 ]] && echo "  - Remove $CLOUDFLARED_BIN"
[[ "$PREEXISTING_DOCKER_GROUP_MEMBER" -eq 0 ]] && echo "  - Remove $TARGET_USER from docker group"
[[ "$PREEXISTING_HOME_GO" -eq 0 ]] && echo "  - Remove $HOME/go (Go module/build cache)"
echo "  - Run sudo apt-get autoremove --purge -y"
echo ""

if [[ "$AUTO_YES" -ne 1 ]]; then
  read -r -p "Proceed with revert? [y/N] " REPLY
  if [[ ! "$REPLY" =~ ^[Yy]$ ]]; then
    echo "Aborted."
    exit 0
  fi
fi

sudo -v

# Stop any running cloudflared tunnels
if pgrep -x cloudflared >/dev/null 2>&1; then
  echo "==> Stopping running cloudflared processes..."
  pkill -x cloudflared || true
fi

# Clean up Docker workloads & daemon if we installed docker.io
if [[ "$PREINSTALLED_docker_io" -eq 0 ]]; then
  if command -v docker >/dev/null 2>&1 && sudo systemctl is-active --quiet docker; then
    echo "==> Stopping and removing all Docker containers..."
    CONTAINERS="$(sudo docker ps -aq || true)"
    if [[ -n "$CONTAINERS" ]]; then
      sudo docker rm -f $CONTAINERS || true
    fi
    echo "==> Pruning Docker images, volumes, and networks..."
    sudo docker system prune -af --volumes || true
  fi

  echo "==> Stopping and disabling docker & containerd services..."
  sudo systemctl stop docker.socket docker.service containerd.service 2>/dev/null || true
  sudo systemctl disable docker.socket docker.service containerd.service 2>/dev/null || true
fi

if [[ "$PREEXISTING_DOCKER_GROUP_MEMBER" -eq 0 ]]; then
  if getent group docker >/dev/null 2>&1 && id -nG "$TARGET_USER" | grep -qw docker; then
    echo "==> Removing $TARGET_USER from docker group..."
    sudo gpasswd -d "$TARGET_USER" docker || true
  fi
fi

PKGS_TO_PURGE=()
[[ "$PREINSTALLED_docker_compose" -eq 0 ]] && PKGS_TO_PURGE+=(docker-compose)
[[ "$PREINSTALLED_docker_io" -eq 0 ]] && PKGS_TO_PURGE+=(docker.io)
[[ "$PREINSTALLED_golang_go" -eq 0 ]] && PKGS_TO_PURGE+=(golang-go)

if [[ "${#PKGS_TO_PURGE[@]}" -gt 0 ]]; then
  echo "==> Purging packages: ${PKGS_TO_PURGE[*]}..."
  sudo apt-get purge -y "${PKGS_TO_PURGE[@]}" || true
  echo "==> Autoremoving unused dependencies..."
  sudo apt-get autoremove --purge -y
fi

if [[ "$PREINSTALLED_docker_io" -eq 0 ]]; then
  echo "==> Removing Docker & containerd data directories..."
  sudo rm -rf /var/lib/docker /var/lib/containerd /etc/docker /run/docker.sock
  if getent group docker >/dev/null 2>&1; then
    sudo groupdel docker 2>/dev/null || true
  fi
fi

if [[ "$PREINSTALLED_cloudflared" -eq 0 && -e "$CLOUDFLARED_BIN" ]]; then
  echo "==> Removing $CLOUDFLARED_BIN..."
  sudo rm -f "$CLOUDFLARED_BIN"
fi

if [[ "$PREEXISTING_HOME_GO" -eq 0 && -d "$HOME/go" ]]; then
  echo "==> Removing Go cache directory ($HOME/go)..."
  chmod -R u+w "$HOME/go" 2>/dev/null || true
  rm -rf "$HOME/go"
fi

rm -f "$MANIFEST"

echo ""
echo "==> Revert complete! Your OS is back to its pre-PoC package state."
echo "NOTE: If you still have a shell open where 'docker' group was active, open a fresh terminal."
