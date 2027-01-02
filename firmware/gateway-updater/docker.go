package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"
)

type composeDocker struct {
	dir       string
	hostDir   string
	container string
}

func newComposeDocker(dir string) (*composeDocker, error) {
	container, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	output, err := run("inspect", "-f", "{{json .Mounts}}", container)
	if err != nil {
		return nil, fmt.Errorf("cannot inspect the container of the updater: %w", err)
	}
	var mounts []struct{ Source, Destination string }
	if err := json.Unmarshal([]byte(output), &mounts); err != nil {
		return nil, err
	}
	for _, mount := range mounts {
		if mount.Destination == dir {
			return &composeDocker{dir, mount.Source, container}, nil
		}
	}
	return nil, fmt.Errorf("the directory of the gateway is not mounted at %s", dir)
}

func (d *composeDocker) Validate(file string) error {
	_, err := d.compose(file, "config", "--quiet")
	return err
}

func (d *composeDocker) Pull(file string) error {
	_, err := d.compose(file, "pull", "--quiet")
	return err
}

func (d *composeDocker) Up(file, service string) error {
	_, err := d.compose(file, "up", "--detach", service)
	return err
}

func (d *composeDocker) Services(file string) ([]string, error) {
	output, err := d.compose(file, "config", "--services")
	return strings.Fields(output), err
}

func (d *composeDocker) ContainerID(file, service string) (string, error) {
	output, err := d.compose(file, "ps", "--all", "--quiet", service)
	return strings.TrimSpace(output), err
}

func (d *composeDocker) State(id string) (string, int, error) {
	output, err := run("inspect", "-f", "{{json .}}", id)
	if err != nil {
		return "", 0, err
	}
	var container struct {
		RestartCount int
		State        struct{ Status string }
	}
	err = json.Unmarshal([]byte(output), &container)
	return container.State.Status, container.RestartCount, err
}

func (d *composeDocker) Logs(id string) (string, error) {
	output, err := exec.Command("docker", "logs", id).CombinedOutput()
	return string(output), err
}

func (d *composeDocker) Images(file string) ([]string, error) {
	output, err := d.compose(file, "config", "--images")
	return strings.Fields(output), err
}

func (d *composeDocker) RemoveImage(image string) error {
	_, err := run("image", "rm", image)
	return err
}

func (d *composeDocker) HelperRuns() bool {
	status, _, err := d.State(helperName)
	return err == nil && (status == "running" || status == "restarting")
}

func (d *composeDocker) StartHelper() error {
	image, err := run("inspect", "-f", "{{.Image}}", d.container)
	if err != nil {
		return err
	}
	d.RemoveHelper()
	// unless-stopped, because the helper has to continue after a power cut
	_, err = run("run", "--detach", "--name", helperName, "--hostname", helperName,
		"--restart", "unless-stopped", "--network", "host", "--volumes-from", d.container,
		"--env", "TZ", "--env", "CHECK_TIME", "--env", "SSL_CERT_FILE",
		strings.TrimSpace(image), helperCommand)
	return err
}

func (d *composeDocker) RemoveHelper() error {
	_, err := run("rm", "--force", helperName)
	return err
}

func (d *composeDocker) compose(file string, args ...string) (string, error) {
	return run(append([]string{
		"compose",
		"--project-directory", d.hostDir,
		"--env-file", path.Join(d.dir, ".env"),
		"--file", path.Join(d.dir, file),
	}, args...)...)
}

func run(args ...string) (string, error) {
	var stdout, stderr bytes.Buffer
	command := exec.Command("docker", args...)
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, lastLines(stderr.String(), 20))
	}
	return stdout.String(), nil
}
