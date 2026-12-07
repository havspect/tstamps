package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

const demoSkill = `---
name: demo
description: A demo skill.
---

# Demo

Read references/notes.md.
`

// demoFS is a valid skill with one reference beside its SKILL.md.
func demoFS() fstest.MapFS {
	return fstest.MapFS{
		"demo/SKILL.md":            &fstest.MapFile{Data: []byte(demoSkill)},
		"demo/references/notes.md": &fstest.MapFile{Data: []byte("# Notes\n")},
	}
}

func TestEmbeddedCatalogue(t *testing.T) {
	catalog := Embedded()
	listed := catalog.List()
	if len(listed) != 1 {
		t.Fatalf("embedded skills = %d, want 1", len(listed))
	}

	skill := listed[0]
	if skill.Name != "tstamps" {
		t.Errorf("name = %q, want tstamps", skill.Name)
	}
	if skill.URI != "skill://tstamps/SKILL.md" {
		t.Errorf("uri = %q, want skill://tstamps/SKILL.md", skill.URI)
	}
	if !strings.HasPrefix(skill.Description, "Log, correct and read time") {
		t.Errorf("description = %q, want the skill's own description", skill.Description)
	}
	if skill.Frontmatter["name"] != "tstamps" {
		t.Errorf("frontmatter name = %v, want tstamps", skill.Frontmatter["name"])
	}

	wantPaths := []string{"SKILL.md", "references/from-agent-history.md", "references/from-calendar.md"}
	if len(skill.Files) != len(wantPaths) {
		t.Fatalf("files = %d, want %d", len(skill.Files), len(wantPaths))
	}
	for i, want := range wantPaths {
		if got := skill.Files[i].Path; got != want {
			t.Errorf("file %d = %q, want %q", i, got, want)
		}
	}
	if got := skill.Files[0].MIME; got != "text/markdown" {
		t.Errorf("SKILL.md media type = %q, want text/markdown", got)
	}
}

func TestEmbeddedDigestsMatchContent(t *testing.T) {
	for _, file := range Embedded().Files() {
		sum := sha256.Sum256(file.Content)
		want := "sha256:" + hex.EncodeToString(sum[:])
		if file.Digest != want {
			t.Errorf("%s: digest = %q, want %q", file.URI, file.Digest, want)
		}
		if file.Size != len(file.Content) {
			t.Errorf("%s: size = %d, want %d", file.URI, file.Size, len(file.Content))
		}
	}
}

func TestLookup(t *testing.T) {
	catalog := Embedded()

	skill, err := catalog.Skill("skill://tstamps/SKILL.md")
	if err != nil {
		t.Fatalf("Skill: %v", err)
	}
	if skill.Name != "tstamps" {
		t.Errorf("Skill name = %q, want tstamps", skill.Name)
	}

	file, err := catalog.File("skill://tstamps/references/from-calendar.md")
	if err != nil {
		t.Fatalf("File: %v", err)
	}
	if !strings.Contains(string(file.Content), "# Deriving entries from a calendar") {
		t.Errorf("file content does not start with its heading:\n%s", file.Content)
	}

	for _, uri := range []string{"skill://nobody/SKILL.md", "skill://tstamps/nope.md"} {
		if _, err := catalog.Skill(uri); !errors.Is(err, ErrNotFound) {
			t.Errorf("Skill(%q) error = %v, want ErrNotFound", uri, err)
		}
		if _, err := catalog.File(uri); !errors.Is(err, ErrNotFound) {
			t.Errorf("File(%q) error = %v, want ErrNotFound", uri, err)
		}
	}
}

func TestLoad(t *testing.T) {
	catalog, err := Load(demoFS())
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	listed := catalog.List()
	if len(listed) != 1 {
		t.Fatalf("skills = %d, want 1", len(listed))
	}
	if got := listed[0].Files[1].URI; got != "skill://demo/references/notes.md" {
		t.Errorf("reference uri = %q, want skill://demo/references/notes.md", got)
	}
	if got := catalog.Files(); len(got) != 2 {
		t.Errorf("files = %d, want 2", len(got))
	}
}

func TestLoadEmpty(t *testing.T) {
	catalog, err := Load(fstest.MapFS{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := catalog.List(); len(got) != 0 {
		t.Errorf("skills = %d, want none", len(got))
	}
}

func TestLoadRejectsBadSkills(t *testing.T) {
	tooMany := fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte(demoSkill)}}
	for i := range maxFiles {
		tooMany[fmt.Sprintf("demo/references/%03d.md", i)] = &fstest.MapFile{Data: []byte("x\n")}
	}

	tests := []struct {
		name string
		fsys fstest.MapFS
		want string
	}{
		{
			name: "no frontmatter",
			fsys: fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte("# Demo\n")}},
			want: "does not open with a --- frontmatter block",
		},
		{
			name: "unclosed frontmatter",
			fsys: fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: demo\n")}},
			want: "frontmatter is not closed",
		},
		{
			name: "no name",
			fsys: fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte("---\ndescription: A demo.\n---\n")}},
			want: "frontmatter has no name",
		},
		{
			name: "no description",
			fsys: fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: demo\n---\n")}},
			want: "frontmatter has no description",
		},
		{
			name: "name does not match the directory",
			fsys: fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: other\ndescription: A demo.\n---\n")}},
			want: "does not match the directory",
		},
		{
			name: "name breaks the naming rule",
			fsys: fstest.MapFS{"demo_skill/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: demo_skill\ndescription: A demo.\n---\n")}},
			want: "breaks the Agent Skills naming rule",
		},
		{
			name: "more files than the extension allows",
			fsys: tooMany,
			want: "more than 512 files",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := Load(test.fsys)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Load error = %v, want %q", err, test.want)
			}
		})
	}
}

// TestLoadNeedsMatchingDirectory covers a nested skill whose name and directory
// disagree: every skill is named for its own directory.
func TestLoadNeedsMatchingDirectory(t *testing.T) {
	fsys := fstest.MapFS{
		"demo/SKILL.md": &fstest.MapFile{Data: []byte("---\nname: demo\ndescription: A demo.\n---\n")},
		"nested/SKILL.md": &fstest.MapFile{
			Data: []byte("---\nname: deeply-nested\ndescription: A nested skill.\n---\n"),
		},
	}
	_, err := Load(fsys)
	if err == nil || !strings.Contains(err.Error(), `name "deeply-nested" does not match the directory`) {
		t.Fatalf("Load error = %v, want the nested skill refused", err)
	}
}

func TestURIsAreReadable(t *testing.T) {
	catalog := Embedded()
	err := fs.WalkDir(embedded, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		uri := "skill://" + p
		if _, err := catalog.File(uri); err != nil {
			t.Errorf("File(%q) from path %q: %v", uri, p, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

// TestLoadAcceptsCRLF keeps a Windows checkout building: the embedded text is
// read from the working tree, line endings and all.
func TestLoadAcceptsCRLF(t *testing.T) {
	doc := strings.ReplaceAll(demoSkill, "\n", "\r\n")
	fsys := fstest.MapFS{"demo/SKILL.md": &fstest.MapFile{Data: []byte(doc)}}
	if _, err := Load(fsys); err != nil {
		t.Fatalf("Load: %v", err)
	}
}
