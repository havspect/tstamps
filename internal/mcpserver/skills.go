package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/havspect/tstamps/internal/skills"
)

// skillsExtension is the identifier under which the server declares the MCP
// Skills extension, io.modelcontextprotocol/skills (SEP-2640), in
// server/discover and in initialize. The extension serves a skill as ordinary
// resources and adds two methods that enumerate them, so a client that does
// not implement it still reads skill:// URIs like any other resource.
const skillsExtension = "io.modelcontextprotocol/skills"

// skillTTLMs is how long a client may cache a skill entry. The text is
// compiled into the binary, so it changes only with a new build.
const skillTTLMs = 3_600_000

// publicScope marks skill entries as cacheable by anyone: the text is part of
// the binary, not of the caller's data.
const publicScope = "public"

// complete is the resultType every response to the extension carries.
const complete = "complete"

// skillsInstructions points a client at the skill before it calls a tool. The
// server names the URI it actually serves, so a client without the extension
// still finds the skill through the instructions.
func skillsInstructions(catalog *skills.Catalog) string {
	listed := catalog.List()
	if len(listed) == 0 {
		return ""
	}
	// The catalogue's first skill is the one that documents these tools.
	return fmt.Sprintf("Read %s before you log, correct or read time. "+
		"It carries the rules these tools follow: the entry's timezone decides the day, "+
		"a person has one running entry, and a write waits for the user's confirmation.",
		listed[0].URI)
}

// listSkillsResult is the answer to skills/list. The SDK marks only its own
// result types complete, so the extension's resultType travels in a field of
// its own.
type listSkillsResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
	sdk.Cacheable
	Skills []skillEntry `json:"skills"`
}

// getSkillResult is the answer to skills/get.
type getSkillResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
	sdk.Cacheable
	Skill skillEntry `json:"skill"`
}

// skillEntry describes one skill: the URI of its SKILL.md, the frontmatter
// verbatim, and every file a client may read under it.
type skillEntry struct {
	URI         string          `json:"uri"`
	Frontmatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

// skillResource is one file of a skill, with the digest and size a host checks
// a read against.
type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

// getSkillParams names the skill a client asks for by the URI of its SKILL.md.
type getSkillParams struct {
	sdk.ParamsBase
	URI string `json:"uri"`
}

// skillsCapabilities is the server's declared capability set before the SDK
// infers tools and resources: the skills extension and nothing else.
func skillsCapabilities() *sdk.ServerCapabilities {
	caps := &sdk.ServerCapabilities{}
	caps.AddExtension(skillsExtension, nil)
	return caps
}

// registerSkills publishes the catalogue as resources, and adds the two
// methods that enumerate it.
func registerSkills(s *sdk.Server, catalog *skills.Catalog) error {
	for _, skill := range catalog.List() {
		for _, file := range skill.Files {
			s.AddResource(resourceFor(skill, file), readSkillFile(file))
		}
	}

	// skills/list has one page for now, so it ignores a cursor: the catalogue
	// is compiled in and never outgrows one page.
	if err := sdk.AddReceivingCustomMethod(s, "skills/list",
		func(context.Context, *sdk.ServerSession, *sdk.ParamsBase) (*listSkillsResult, error) {
			listed := catalog.List()
			entries := make([]skillEntry, 0, len(listed))
			for _, skill := range listed {
				entries = append(entries, entryFor(skill))
			}
			return &listSkillsResult{
				ResultType: complete,
				Cacheable:  sdk.Cacheable{TTLMs: skillTTLMs, CacheScope: publicScope},
				Skills:     entries,
			}, nil
		}); err != nil {
		return err
	}

	return sdk.AddReceivingCustomMethod(s, "skills/get",
		func(_ context.Context, _ *sdk.ServerSession, params *getSkillParams) (*getSkillResult, error) {
			if params == nil || params.URI == "" {
				return nil, &jsonrpc.Error{
					Code:    jsonrpc.CodeInvalidParams,
					Message: "skills/get needs the uri of a SKILL.md",
				}
			}
			skill, err := catalog.Skill(params.URI)
			if errors.Is(err, skills.ErrNotFound) {
				return nil, &jsonrpc.Error{
					Code:    jsonrpc.CodeInvalidParams,
					Message: fmt.Sprintf("No skill is served at %s", params.URI),
				}
			}
			if err != nil {
				return nil, err
			}
			return &getSkillResult{
				ResultType: complete,
				Cacheable:  sdk.Cacheable{TTLMs: skillTTLMs, CacheScope: publicScope},
				Skill:      entryFor(skill),
			}, nil
		})
}

// resourceFor describes one skill file to the resource listing. The SKILL.md
// carries the skill's own name and description, so a client that only reads
// resources/list can still tell the skills apart.
func resourceFor(skill skills.Skill, file skills.File) *sdk.Resource {
	resource := &sdk.Resource{
		URI:      file.URI,
		Name:     path.Base(file.Path),
		MIMEType: file.MIME,
		Size:     int64(file.Size),
	}
	if file.Path == skills.SkillFile {
		resource.Name = skill.Name
		resource.Description = skill.Description
	}
	return resource
}

// readSkillFile answers resources/read for one skill file.
func readSkillFile(file skills.File) sdk.ResourceHandler {
	return func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		contents := &sdk.ResourceContents{URI: file.URI, MIMEType: file.MIME}
		if strings.HasPrefix(file.MIME, "text/") {
			contents.Text = string(file.Content)
		} else {
			contents.Blob = file.Content
		}
		return &sdk.ReadResourceResult{
			Cacheable: sdk.Cacheable{TTLMs: skillTTLMs, CacheScope: publicScope},
			Contents:  []*sdk.ResourceContents{contents},
		}, nil
	}
}

// entryFor maps one skill to the entry both methods answer with.
func entryFor(skill skills.Skill) skillEntry {
	files := make([]skillResource, 0, len(skill.Files))
	for _, file := range skill.Files {
		files = append(files, skillResource{URI: file.URI, Digest: file.Digest, Size: file.Size})
	}
	return skillEntry{
		URI:         skill.URI,
		Frontmatter: skill.Frontmatter,
		Resources:   files,
	}
}
