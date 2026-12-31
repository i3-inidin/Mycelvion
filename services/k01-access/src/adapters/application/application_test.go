package application_test

import (
	"maps"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/i3-inidin/Mycelvion/services/k01-access/src/adapters/application"
)

// built is a small application, and digest what sha256sum says about it with the commands of the
// Dockerfile. Capital letters come before small ones there.
var built = map[string]string{
	"index.html":             "<p>page</p>",
	"assets/app-B2.js":       "let a;",
	"assets/app-a1.css":      "a{}",
	"assets/licences-0f.txt": "MIT",
}

const digest = "6be60ef05ff5da712b2c4bd2ccfd01b77931168c83e667831f332e73a9e04dfb"

// image returns the files as they are in an image.
func image(files map[string]string) fstest.MapFS {
	made := fstest.MapFS{}
	for name, content := range files {
		made[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return made
}

func TestEveryFileHasItsType(t *testing.T) {
	made, err := application.Load(image(built), digest)
	if err != nil {
		t.Fatal(err)
	}
	if string(made.Page()) != built["index.html"] {
		t.Errorf("the page is %q", made.Page())
	}
	for name, expected := range map[string]string{
		"app-B2.js":       "text/javascript; charset=utf-8",
		"app-a1.css":      "text/css; charset=utf-8",
		"licences-0f.txt": "text/plain; charset=utf-8",
	} {
		content, mediaType, found := made.File(name)
		if !found || string(content) != built["assets/"+name] || mediaType != expected {
			t.Errorf("%s: %q, %s, %t", name, content, mediaType, found)
		}
	}
	for _, name := range []string{"index.html", "app-C3.js", "../index.html", "assets/app-B2.js", ""} {
		if _, _, found := made.File(name); found {
			t.Errorf("there is a file %q", name)
		}
	}
}

func TestOnlyTheFilesOfTheBuildCount(t *testing.T) {
	for what, change := range map[string]func(map[string]string){
		"nothing":            func(files map[string]string) { clear(files) },
		"no page":            func(files map[string]string) { delete(files, "index.html") },
		"no script":          func(files map[string]string) { delete(files, "assets/app-B2.js") },
		"another script":     func(files map[string]string) { files["assets/app-B2.js"] = "let b;" },
		"an empty script":    func(files map[string]string) { files["assets/app-B2.js"] = "" },
		"one more file":      func(files map[string]string) { files["assets/app-D4.js"] = "let d;" },
		"a file with a name": func(files map[string]string) { files["assets/app-B3.js"] = files["assets/app-B2.js"] },
	} {
		files := maps.Clone(built)
		change(files)
		if _, err := application.Load(image(files), digest); err == nil || !strings.Contains(err.Error(), digest) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if _, err := application.Load(image(built), ""); err == nil {
		t.Error("a program without an application starts")
	}
}

// Such a build is wrong from the beginning, so its digest does not help.
func TestABuildThatNobodyCanUseIsNoApplication(t *testing.T) {
	for what, files := range map[string]map[string]string{
		"nothing":               {},
		"an empty page":         {"index.html": "", "assets/app-B2.js": "let a;"},
		"a file beside":         {"index.html": "page", "notes.txt": "note"},
		"a type without a name": {"index.html": "page", "assets/app.wasm": "code"},
		"a font":                {"index.html": "page", "assets/text-a1.woff2": "font"},
		"a picture":             {"index.html": "page", "assets/logo-b2.png": "picture"},
	} {
		content := map[string][]byte{}
		for name, text := range files {
			content[name] = []byte(text)
		}
		if _, err := application.Load(image(files), application.Digest(content)); err == nil {
			t.Errorf("%s: this is an application", what)
		}
	}
}
