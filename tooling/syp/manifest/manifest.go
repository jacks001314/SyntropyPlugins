// Package manifest loads and validates Syntropy Plugin Platform v2 manifests.
package manifest

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const SchemaVersion = "syntropy.plugin/v2"

var (
	idPattern      = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[.-][a-z0-9]+)*$`)
	methodPattern  = regexp.MustCompile(`^[a-z][a-z0-9]*(?:[._-][a-z0-9]+)*$`)
	versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?$`)
)

type Manifest struct {
	SchemaVersion string              `yaml:"schemaVersion" json:"schemaVersion"`
	ID            string              `yaml:"id" json:"id"`
	Version       string              `yaml:"version" json:"version"`
	Publisher     string              `yaml:"publisher" json:"publisher"`
	DisplayName   string              `yaml:"displayName" json:"displayName"`
	Icon          string              `yaml:"icon,omitempty" json:"icon,omitempty"`
	Description   string              `yaml:"description,omitempty" json:"description,omitempty"`
	Artifacts     map[string]Artifact `yaml:"artifacts" json:"artifacts"`
	Services      []Service           `yaml:"services" json:"services"`
	Agent         Agent               `yaml:"agent,omitempty" json:"agent,omitempty"`
	App           App                 `yaml:"app,omitempty" json:"app,omitempty"`
	Views         []View              `yaml:"views,omitempty" json:"views,omitempty"`
	Permissions   Permissions         `yaml:"permissions,omitempty" json:"permissions,omitempty"`
	Secrets       []Secret            `yaml:"secrets,omitempty" json:"secrets,omitempty"`
	Data          Data                `yaml:"data,omitempty" json:"data,omitempty"`
}

type Artifact struct {
	Entry string `yaml:"entry" json:"entry"`
}

type Service struct {
	ID        string    `yaml:"id" json:"id"`
	Args      []string  `yaml:"args,omitempty" json:"args,omitempty"`
	Transport string    `yaml:"transport" json:"transport"`
	Health    Health    `yaml:"health" json:"health"`
	Placement Placement `yaml:"placement" json:"placement"`
}

type Health struct {
	Method string `yaml:"method" json:"method"`
}

type Placement struct {
	Mode        string            `yaml:"mode" json:"mode"`
	Constraints map[string]string `yaml:"constraints,omitempty" json:"constraints,omitempty"`
}

type Permissions struct {
	Required []string `yaml:"required,omitempty" json:"required,omitempty"`
	Optional []string `yaml:"optional,omitempty" json:"optional,omitempty"`
}

type Secret struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Required    bool   `yaml:"required,omitempty" json:"required,omitempty"`
}

type Data struct {
	Mode          string `yaml:"mode,omitempty" json:"mode,omitempty"`
	SingleWriter  bool   `yaml:"singleWriter,omitempty" json:"singleWriter,omitempty"`
	SchemaVersion int    `yaml:"schemaVersion,omitempty" json:"schemaVersion,omitempty"`
}

type Agent struct {
	Instructions string `yaml:"instructions" json:"instructions"`
	Tools        []Tool `yaml:"tools,omitempty" json:"tools,omitempty"`
}

// App declares the API surface the interactive plugin UI may invoke. App
// methods are exposed to the user principal only; Agents cannot reach them
// unless the same method is also listed under Agent.Tools.
type App struct {
	API []Tool `yaml:"api,omitempty" json:"api,omitempty"`
}

type Tool struct {
	Name        string `yaml:"name" json:"name"`
	Method      string `yaml:"method" json:"method"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}
type View struct {
	ID    string `yaml:"id" json:"id"`
	Kind  string `yaml:"kind" json:"kind"`
	Slot  string `yaml:"slot,omitempty" json:"slot,omitempty"`
	Entry string `yaml:"entry" json:"entry"`
}

func Parse(r io.Reader) (Manifest, error) {
	dec := yaml.NewDecoder(io.LimitReader(r, 1<<20))
	dec.KnownFields(true)
	var value Manifest
	if err := dec.Decode(&value); err != nil {
		return Manifest{}, fmt.Errorf("decode plugin manifest: %w", err)
	}
	if err := value.Validate(); err != nil {
		return Manifest{}, err
	}
	return value, nil
}

func (m Manifest) Validate() error {
	var problems []string
	if m.SchemaVersion != SchemaVersion {
		problems = append(problems, "schemaVersion must be "+SchemaVersion)
	}
	if !idPattern.MatchString(m.ID) || len(m.ID) > 128 {
		problems = append(problems, "id must be lowercase dot/dash segments")
	}
	if !versionPattern.MatchString(m.Version) {
		problems = append(problems, "version must be semantic version syntax")
	}
	if !idPattern.MatchString(m.Publisher) || len(m.Publisher) > 128 {
		problems = append(problems, "publisher must be lowercase dot/dash segments")
	}
	if strings.TrimSpace(m.DisplayName) == "" || len(m.DisplayName) > 120 {
		problems = append(problems, "displayName is required and must be at most 120 characters")
	}
	if m.Icon != "" {
		if err := validateRelativePath(m.Icon); err != nil {
			problems = append(problems, fmt.Sprintf("icon: %v", err))
		}
	}
	if len(m.Artifacts) == 0 {
		problems = append(problems, "at least one artifact is required")
	}
	for platform, artifact := range m.Artifacts {
		if !validPlatform(platform) {
			problems = append(problems, fmt.Sprintf("artifact platform %q is invalid", platform))
		}
		if err := validateRelativePath(artifact.Entry); err != nil {
			problems = append(problems, fmt.Sprintf("artifact %q entry: %v", platform, err))
		}
	}
	seenServices := map[string]struct{}{}
	if len(m.Services) == 0 {
		problems = append(problems, "at least one service is required")
	}
	for _, service := range m.Services {
		if !idPattern.MatchString(service.ID) {
			problems = append(problems, fmt.Sprintf("service id %q is invalid", service.ID))
		}
		if _, exists := seenServices[service.ID]; exists {
			problems = append(problems, fmt.Sprintf("service id %q is duplicated", service.ID))
		}
		seenServices[service.ID] = struct{}{}
		if service.Transport != "jsonl" && service.Transport != "connect" && service.Transport != "mcp" {
			problems = append(problems, fmt.Sprintf("service %q transport is unsupported", service.ID))
		}
		if service.Health.Method == "" {
			problems = append(problems, fmt.Sprintf("service %q health method is required", service.ID))
		}
		if service.Placement.Mode != "singleton" && service.Placement.Mode != "agent-local" && service.Placement.Mode != "job" {
			problems = append(problems, fmt.Sprintf("service %q placement mode is unsupported", service.ID))
		}
	}
	seenTools := map[string]struct{}{}
	if m.Agent.Instructions != "agent.md" {
		problems = append(problems, "agent instructions must reference agent.md")
	}
	for _, tool := range m.Agent.Tools {
		if !idPattern.MatchString(tool.Name) {
			problems = append(problems, fmt.Sprintf("agent tool name %q is invalid", tool.Name))
		}
		if !methodPattern.MatchString(tool.Method) || strings.HasPrefix(tool.Method, "plugin.") {
			problems = append(problems, fmt.Sprintf("agent tool method %q is invalid", tool.Method))
		}
		if _, exists := seenTools[tool.Name]; exists {
			problems = append(problems, fmt.Sprintf("agent tool name %q is duplicated", tool.Name))
		}
		seenTools[tool.Name] = struct{}{}
	}
	seenAppMethods := map[string]struct{}{}
	for _, api := range m.App.API {
		if !methodPattern.MatchString(api.Method) || strings.HasPrefix(api.Method, "plugin.") {
			problems = append(problems, fmt.Sprintf("app api method %q is invalid", api.Method))
		}
		if api.Name != "" && !idPattern.MatchString(api.Name) {
			problems = append(problems, fmt.Sprintf("app api name %q is invalid", api.Name))
		}
		if _, exists := seenAppMethods[api.Method]; exists {
			problems = append(problems, fmt.Sprintf("app api method %q is duplicated", api.Method))
		}
		seenAppMethods[api.Method] = struct{}{}
	}
	if len(m.Views) == 0 {
		problems = append(problems, "at least one app view is required")
	}
	seenViews := map[string]struct{}{}
	for _, view := range m.Views {
		if !idPattern.MatchString(view.ID) {
			problems = append(problems, fmt.Sprintf("view id %q is invalid", view.ID))
		}
		if view.Kind != "app" {
			problems = append(problems, fmt.Sprintf("view %q kind must be app", view.ID))
		}
		if err := validateRelativePath(view.Entry); err != nil {
			problems = append(problems, fmt.Sprintf("view %q entry: %v", view.ID, err))
		} else if !strings.HasSuffix(strings.ToLower(view.Entry), ".html") {
			problems = append(problems, fmt.Sprintf("view %q entry must be an HTML document", view.ID))
		}
		if _, exists := seenViews[view.ID]; exists {
			problems = append(problems, fmt.Sprintf("view id %q is duplicated", view.ID))
		}
		seenViews[view.ID] = struct{}{}
	}
	seenSecrets := map[string]struct{}{}
	for _, secret := range m.Secrets {
		if !validSecretName(secret.Name) {
			problems = append(problems, fmt.Sprintf("secret name %q is invalid", secret.Name))
		}
		if _, exists := seenSecrets[secret.Name]; exists {
			problems = append(problems, fmt.Sprintf("secret name %q is duplicated", secret.Name))
		}
		seenSecrets[secret.Name] = struct{}{}
	}
	if m.Data.SchemaVersion < 0 {
		problems = append(problems, "data schemaVersion cannot be negative")
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return errors.New("invalid plugin manifest: " + strings.Join(problems, "; "))
	}
	return nil
}

func validSecretName(value string) bool {
	if value == "" {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '_' {
			continue
		}
		return false
	}
	return true
}

func validPlatform(value string) bool {
	parts := strings.Split(value, "-")
	if len(parts) != 2 {
		return false
	}
	validOS := parts[0] == "windows" || parts[0] == "linux" || parts[0] == "darwin"
	validArch := parts[1] == "amd64" || parts[1] == "arm64"
	return validOS && validArch
}

func validateRelativePath(value string) error {
	if value == "" || strings.HasPrefix(value, "/") || strings.HasPrefix(value, `\`) || strings.Contains(value, `\`) {
		return errors.New("must be a non-empty slash-separated relative path")
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." {
			return errors.New("contains an unsafe path segment")
		}
	}
	return nil
}
