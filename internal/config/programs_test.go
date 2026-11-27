package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestLoadPrograms(t *testing.T) {
	t.Parallel()

	t.Run("loads valid json with BOM and defaults", func(t *testing.T) {
		t.Parallel()

		cfgPath := filepath.Join(t.TempDir(), "programs.json")
		raw := "\ufeff" + `{
			"programs": [
				{
					"name": "glassfish-domain1",
					"command": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin\\asadmin.bat",
					"args": ["start-domain", "domain1"],
					"work_dir": "C:\\ST\\APP\\glassfish-4.1.2\\glassfish\\bin"
				},
				{
					"name": "secondary-app",
					"enabled": false,
					"command": "C:\\App\\service.exe",
					"wait": false,
					"timeout": "45s",
					"delay_after": "3s"
				}
			]
		}`

		if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
			t.Fatalf("write programs.json: %v", err)
		}

		programs, err := LoadPrograms(cfgPath)
		if err != nil {
			t.Fatalf("LoadPrograms error: %v", err)
		}
		if len(programs) != 2 {
			t.Fatalf("len(programs) = %d, want 2", len(programs))
		}

		gf := programs[0]
		if gf.Name != "glassfish-domain1" || !gf.Enabled || !gf.Wait {
			t.Errorf("unexpected glassfish config: %+v", gf)
		}
		if gf.Command != `C:\ST\APP\glassfish-4.1.2\glassfish\bin\asadmin.bat` {
			t.Errorf("Command = %q", gf.Command)
		}
		if !reflect.DeepEqual(gf.Args, []string{"start-domain", "domain1"}) {
			t.Errorf("Args = %v", gf.Args)
		}
		if gf.Timeout != DefaultProgramTimeout {
			t.Errorf("Timeout = %v, want %v", gf.Timeout, DefaultProgramTimeout)
		}

		sec := programs[1]
		if sec.Enabled || sec.Wait || sec.Timeout != 45*time.Second || sec.DelayAfter != 3*time.Second {
			t.Errorf("unexpected secondary config: %+v", sec)
		}
	})

	t.Run("rejects invalid entries", func(t *testing.T) {
		t.Parallel()

		badJSONs := []string{
			`{not valid json`,
			`{"programs":[{"name":"","command":"a.exe"}]}`,
			`{"programs":[{"name":"app","command":""}]}`,
			`{"programs":[{"name":"app","command":"a.exe","timeout":"0s"}]}`,
			`{"programs":[{"name":"app","command":"a.exe","delay_after":"-1s"}]}`,
		}

		for i, raw := range badJSONs {
			cfgPath := filepath.Join(t.TempDir(), "programs.json")
			if err := os.WriteFile(cfgPath, []byte(raw), 0o644); err != nil {
				t.Fatalf("write bad case %d: %v", i, err)
			}
			if _, err := LoadPrograms(cfgPath); err == nil {
				t.Errorf("case %d: expected error for %s, got nil", i, raw)
			}
		}
	})
}
