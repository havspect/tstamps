// Package skills holds the agent skills the server publishes: the SKILL.md an
// agent reads before it acts, and the references it loads only when it needs
// them.
//
// The text lives beside the code that serves it because a skill that describes
// the tools has to ship with them: a renamed tool or a changed default cannot
// leave the instructions behind (ADR-0026). Load parses each skill and hashes
// every file, so a client that reads a URI gets one digest and one size for
// it.
package skills

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// The limits the skills extension fixes for one skill. A conforming host must
// accept a skill this large, and a server should not publish a larger one.
const (
	maxFiles     = 512
	maxTotalSize = 16 << 20
)

// SkillFile is the file every skill directory must hold.
const SkillFile = "SKILL.md"

// ErrNotFound reports a URI that names no file of any skill.
var ErrNotFound = errors.New("skills: no file served at this URI")

// skillName is the naming rule Agent Skills puts on a skill: lowercase
// letters, digits and single hyphens, and at most 64 characters.
var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

//go:embed tstamps
var embedded embed.FS

// File is one file of one skill.
type File struct {
	// URI is the resource URI of the file: skill://<skill-path>/<file-path>.
	URI string
	// Path is the path of the file inside the skill directory, slash-separated.
	Path string
	// Digest is the SHA-256 of the raw bytes, as sha256:<64 lowercase hex>.
	Digest string
	// Size is the length of the raw bytes.
	Size int
	// MIME is the file's media type.
	MIME string
	// Content holds the raw bytes. A catalog owns them; readers must not
	// modify them.
	Content []byte
}

// Skill is one agent skill: the frontmatter a client reads before it loads
// anything, and every file it may then read.
type Skill struct {
	// Name and Description are the two frontmatter fields Agent Skills
	// requires. The rest of the frontmatter stays in Frontmatter.
	Name        string
	Description string
	// URI is the resource URI of the skill's SKILL.md.
	URI string
	// Frontmatter is SKILL.md's YAML frontmatter, ready to encode as JSON.
	Frontmatter map[string]any
	// Files is SKILL.md followed by the supporting files, in path order.
	Files []File
}

// Catalog is the set of skills one server publishes. A catalog is read-only
// once loaded.
type Catalog struct {
	skills []Skill
	files  map[string]File
}

// Load reads every skill in fsys: a directory that holds a SKILL.md is a
// skill, and the frontmatter name must match the directory's own name.
func Load(fsys fs.FS) (*Catalog, error) {
	var dirs []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == SkillFile {
			dirs = append(dirs, path.Dir(p))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}
	slices.Sort(dirs)

	catalog := &Catalog{files: make(map[string]File)}
	for _, dir := range dirs {
		skill, err := loadSkill(fsys, dir)
		if err != nil {
			return nil, err
		}
		catalog.skills = append(catalog.skills, skill)
		for _, f := range skill.Files {
			catalog.files[f.URI] = f
		}
	}
	return catalog, nil
}

// Embedded returns the skills compiled into the binary.
func Embedded() *Catalog { return embeddedCatalog() }

// embeddedCatalog parses the compiled-in text once. A parse failure is an
// authoring error in this package that its test catches, so the panic cannot
// reach a binary whose tests passed.
var embeddedCatalog = sync.OnceValue(func() *Catalog {
	catalog, err := Load(embedded)
	if err != nil {
		panic(err)
	}
	return catalog
})

// List returns the published skills in URI order.
func (c *Catalog) List() []Skill { return slices.Clone(c.skills) }

// Skill returns the skill whose SKILL.md is at uri.
func (c *Catalog) Skill(uri string) (Skill, error) {
	for _, skill := range c.skills {
		if skill.URI == uri {
			return skill, nil
		}
	}
	return Skill{}, fmt.Errorf("%w: %s", ErrNotFound, uri)
}

// File returns the file at uri.
func (c *Catalog) File(uri string) (File, error) {
	f, ok := c.files[uri]
	if !ok {
		return File{}, fmt.Errorf("%w: %s", ErrNotFound, uri)
	}
	return f, nil
}

// Files returns every file of every skill, in skill and path order.
func (c *Catalog) Files() []File {
	var files []File
	for _, skill := range c.skills {
		files = append(files, skill.Files...)
	}
	return files
}

// loadSkill reads one skill directory: its frontmatter and every file beside
// it.
func loadSkill(fsys fs.FS, dir string) (Skill, error) {
	doc, err := fs.ReadFile(fsys, path.Join(dir, SkillFile))
	if err != nil {
		return Skill{}, fmt.Errorf("skills: %w", err)
	}
	frontmatter, err := parseFrontmatter(doc)
	if err != nil {
		return Skill{}, fmt.Errorf("skills: %s: %w", dir, err)
	}

	skill := Skill{
		URI:         uriFor(dir, SkillFile),
		Frontmatter: frontmatter,
	}
	skill.Name, _ = frontmatter["name"].(string)
	skill.Description, _ = frontmatter["description"].(string)
	switch {
	case skill.Name == "":
		return Skill{}, fmt.Errorf("skills: %s: frontmatter has no name", dir)
	case skill.Name != path.Base(dir):
		return Skill{}, fmt.Errorf("skills: %s: name %q does not match the directory", dir, skill.Name)
	case !skillName.MatchString(skill.Name) || len(skill.Name) > 64:
		return Skill{}, fmt.Errorf("skills: %s: name %q breaks the Agent Skills naming rule", dir, skill.Name)
	case skill.Description == "":
		return Skill{}, fmt.Errorf("skills: %s: frontmatter has no description", dir)
	}

	skill.Files, err = skillFiles(fsys, dir)
	if err != nil {
		return Skill{}, err
	}
	return skill, nil
}

// skillFiles returns every file of one skill, SKILL.md first and the rest in
// path order, with the digest and the size a host checks a read against.
func skillFiles(fsys fs.FS, dir string) ([]File, error) {
	var files []File
	var total int
	err := fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		content, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		files = append(files, File{
			URI:     uriFor(dir, rel),
			Path:    rel,
			Digest:  digestOf(content),
			Size:    len(content),
			MIME:    mediaType(rel),
			Content: content,
		})
		if len(files) > maxFiles {
			return fmt.Errorf("%s: more than %d files", dir, maxFiles)
		}
		total += len(content)
		if total > maxTotalSize {
			return fmt.Errorf("%s: larger than %d bytes", dir, maxTotalSize)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("skills: %w", err)
	}

	slices.SortFunc(files, func(a, b File) int {
		if (a.Path == SkillFile) != (b.Path == SkillFile) {
			if a.Path == SkillFile {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return files, nil
}

// parseFrontmatter returns the YAML frontmatter that a SKILL.md must open
// with, ready to encode as the JSON object a client reads from skills/list.
func parseFrontmatter(doc []byte) (map[string]any, error) {
	const fence = "---\n"
	// A checkout that writes CRLF must parse the same as one that writes LF.
	text := strings.ReplaceAll(string(doc), "\r\n", "\n")
	if !strings.HasPrefix(text, fence) {
		return nil, errors.New("SKILL.md does not open with a --- frontmatter block")
	}
	block, _, ok := strings.Cut(text[len(fence):], "\n---")
	if !ok {
		return nil, errors.New("SKILL.md frontmatter is not closed")
	}
	var frontmatter map[string]any
	if err := yaml.Unmarshal([]byte(block), &frontmatter); err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	return frontmatter, nil
}

// uriFor returns the resource URI of a file inside a skill directory.
func uriFor(dir, file string) string {
	return "skill://" + path.Join(dir, file)
}

// digestOf returns the SHA-256 digest of content in the form the skills
// extension specifies.
func digestOf(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// mediaType returns the media type of a skill file. The text is markdown
// unless a skill ships something else, so the mapping is fixed here rather
// than read from the host's mime database.
func mediaType(file string) string {
	switch path.Ext(file) {
	case ".md":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".txt":
		return "text/plain"
	default:
		return "application/octet-stream"
	}
}
