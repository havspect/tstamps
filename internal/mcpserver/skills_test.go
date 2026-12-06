package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/havspect/tstamps/internal/skills"
)

// connectSkillsClient connects a client that speaks the two methods the skills
// extension adds, so a test can call them like any other.
func connectSkillsClient(t *testing.T) *sdk.ClientSession {
	t.Helper()
	ctx := context.Background()
	t1, t2 := sdk.NewInMemoryTransports()
	if _, err := NewServer(nil).Connect(ctx, t1, nil); err != nil {
		t.Fatalf("connect server: %v", err)
	}

	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	if err := sdk.AddSendingCustomMethod[*sdk.ParamsBase, *listSkillsResult](c, "skills/list"); err != nil {
		t.Fatalf("register skills/list: %v", err)
	}
	if err := sdk.AddSendingCustomMethod[*getSkillParams, *getSkillResult](c, "skills/get"); err != nil {
		t.Fatalf("register skills/get: %v", err)
	}
	cs, err := c.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("connect client: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func TestSkillsExtensionDeclared(t *testing.T) {
	cs := connectSkillsClient(t)
	init := cs.InitializeResult()
	if init == nil || init.Capabilities == nil {
		t.Fatal("the server answered no capabilities")
	}
	settings, ok := init.Capabilities.Extensions[skillsExtension]
	if !ok {
		t.Fatalf("capabilities extensions = %v, want %s", init.Capabilities.Extensions, skillsExtension)
	}
	if _, ok := settings.(map[string]any); !ok {
		t.Errorf("extension settings = %#v, want an object", settings)
	}
	if init.Capabilities.Resources == nil {
		t.Error("the extension needs the resources capability, and none was declared")
	}
}

func TestSkillsList(t *testing.T) {
	cs := connectSkillsClient(t)
	res, err := sdk.CallCustomMethod[*sdk.ParamsBase, *listSkillsResult](
		context.Background(), cs, "skills/list", &sdk.ParamsBase{})
	if err != nil {
		t.Fatalf("skills/list: %v", err)
	}
	if res.ResultType != complete {
		t.Errorf("resultType = %q, want %q", res.ResultType, complete)
	}
	if res.TTLMs != skillTTLMs || res.CacheScope != publicScope {
		t.Errorf("cache = %d/%q, want %d/%q", res.TTLMs, res.CacheScope, skillTTLMs, publicScope)
	}
	if len(res.Skills) != 1 {
		t.Fatalf("skills = %d, want 1", len(res.Skills))
	}

	entry := res.Skills[0]
	if entry.URI != "skill://tstamps/SKILL.md" {
		t.Errorf("uri = %q, want skill://tstamps/SKILL.md", entry.URI)
	}
	if entry.Frontmatter["name"] != "tstamps" {
		t.Errorf("frontmatter name = %v, want tstamps", entry.Frontmatter["name"])
	}
	if len(entry.Resources) != 3 {
		t.Fatalf("resources = %d, want 3", len(entry.Resources))
	}
	if entry.Resources[0].URI != entry.URI {
		t.Errorf("first resource = %q, want the SKILL.md %q", entry.Resources[0].URI, entry.URI)
	}

	file, err := skills.Embedded().File(entry.URI)
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if entry.Resources[0].Digest != file.Digest || entry.Resources[0].Size != file.Size {
		t.Errorf("SKILL.md resource = %+v, want digest %s and size %d",
			entry.Resources[0], file.Digest, file.Size)
	}
}

func TestSkillGet(t *testing.T) {
	cs := connectSkillsClient(t)
	res, err := sdk.CallCustomMethod[*getSkillParams, *getSkillResult](
		context.Background(), cs, "skills/get", &getSkillParams{URI: "skill://tstamps/SKILL.md"})
	if err != nil {
		t.Fatalf("skills/get: %v", err)
	}
	if res.ResultType != complete {
		t.Errorf("resultType = %q, want %q", res.ResultType, complete)
	}
	if res.Skill.URI != "skill://tstamps/SKILL.md" {
		t.Errorf("uri = %q, want skill://tstamps/SKILL.md", res.Skill.URI)
	}
	if res.Skill.Frontmatter["description"] == "" {
		t.Error("frontmatter carries no description")
	}
}

func TestSkillGetRejectsUnknownURI(t *testing.T) {
	cs := connectSkillsClient(t)
	_, err := sdk.CallCustomMethod[*getSkillParams, *getSkillResult](
		context.Background(), cs, "skills/get", &getSkillParams{URI: "skill://nobody/SKILL.md"})
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) {
		t.Fatalf("skills/get error = %v, want a JSON-RPC error", err)
	}
	if rpcErr.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("skills/get code = %d, want %d", rpcErr.Code, jsonrpc.CodeInvalidParams)
	}
	if !strings.Contains(rpcErr.Message, "No skill is served at skill://nobody/SKILL.md") {
		t.Errorf("skills/get message = %q, want the URI it refused", rpcErr.Message)
	}
}

func TestSkillGetNeedsURI(t *testing.T) {
	cs := connectSkillsClient(t)
	_, err := sdk.CallCustomMethod[*getSkillParams, *getSkillResult](
		context.Background(), cs, "skills/get", &getSkillParams{})
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("skills/get error = %v, want %d", err, jsonrpc.CodeInvalidParams)
	}
}

func TestSkillResourcesListed(t *testing.T) {
	cs := connectSkillsClient(t)
	res, err := cs.ListResources(context.Background(), &sdk.ListResourcesParams{})
	if err != nil {
		t.Fatalf("resources/list: %v", err)
	}
	if len(res.Resources) != 3 {
		t.Fatalf("resources = %d, want the three skill files", len(res.Resources))
	}

	var doc *sdk.Resource
	for _, resource := range res.Resources {
		if resource.URI == "skill://tstamps/SKILL.md" {
			doc = resource
		}
	}
	if doc == nil {
		t.Fatalf("resources/list does not carry the skill: %+v", res.Resources)
	}
	if doc.Name != "tstamps" {
		t.Errorf("SKILL.md resource name = %q, want tstamps", doc.Name)
	}
	if doc.Description == "" {
		t.Error("SKILL.md resource carries no description")
	}
	if doc.MIMEType != "text/markdown" {
		t.Errorf("SKILL.md media type = %q, want text/markdown", doc.MIMEType)
	}
}

func TestSkillResourceRead(t *testing.T) {
	cs := connectSkillsClient(t)
	ctx := context.Background()

	res, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{URI: "skill://tstamps/SKILL.md"})
	if err != nil {
		t.Fatalf("resources/read: %v", err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("contents = %d, want 1", len(res.Contents))
	}
	if res.Contents[0].MIMEType != "text/markdown" {
		t.Errorf("media type = %q, want text/markdown", res.Contents[0].MIMEType)
	}
	if !strings.Contains(res.Contents[0].Text, "## Write policy") {
		t.Error("SKILL.md does not carry its write policy")
	}
	if res.TTLMs != skillTTLMs || res.CacheScope != publicScope {
		t.Errorf("cache = %d/%q, want %d/%q", res.TTLMs, res.CacheScope, skillTTLMs, publicScope)
	}

	reference, err := cs.ReadResource(ctx, &sdk.ReadResourceParams{
		URI: "skill://tstamps/references/from-calendar.md",
	})
	if err != nil {
		t.Fatalf("resources/read of a reference: %v", err)
	}
	if !strings.Contains(reference.Contents[0].Text, "# Deriving entries from a calendar") {
		t.Error("the calendar reference is not its own text")
	}
}

func TestSkillResourceReadRejectsUnknownURI(t *testing.T) {
	cs := connectSkillsClient(t)
	_, err := cs.ReadResource(context.Background(), &sdk.ReadResourceParams{
		URI: "skill://tstamps/references/nope.md",
	})
	var rpcErr *jsonrpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("resources/read error = %v, want %d", err, jsonrpc.CodeInvalidParams)
	}
}

func TestSkillsInstructionPointsAtTheSkill(t *testing.T) {
	cs := connectSkillsClient(t)
	instructions := cs.InitializeResult().Instructions
	if !strings.Contains(instructions, "skill://tstamps/SKILL.md") {
		t.Fatalf("instructions = %q, want the skill's URI", instructions)
	}
}
