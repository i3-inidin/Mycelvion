// Programs that are not ours. Each has a network it shares only with its companion, so that the
// companion is the only way to it, and only the rights its description asks for (K18 LLD 5.1).

package containers

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/i3-inidin/Mycelvion/tools/stand/src/installation"
)

const (
	// companionName and outboundPort are where a program asks its companion for others (contract
	// k18.unit.v1). The name exists only in the network that the two share.
	companionName = "companion"
	outboundPort  = "8480"
)

// addProgram adds a program, the companion before it, and the volume with its data.
func (s *Stand) addProgram(content *file, unit installation.Unit) {
	content.Networks[unit.Workload] = network{Internal: true}
	content.Services[unit.Workload] = s.companion(unit)
	program := s.program(unit)
	if unit.Program.Data != "" {
		content.Volumes[unit.Workload] = struct{}{}
		owner := unit.Workload + "-owner"
		content.Services[owner] = s.owner(unit)
		program.After = map[string]condition{owner: {"service_completed_successfully"}}
	}
	content.Services[unit.Workload+"-program"] = program
}

// companion returns the container before a program. It has the name and the certificate of the program,
// and the addresses of those that the program calls.
func (s *Stand) companion(program installation.Unit) service {
	unit := *s.installation.Companion
	unit.Workload, unit.Programs = program.Workload, program.Programs
	unit.Calls = slices.Concat(unit.Calls, program.Calls)
	described := s.unit(unit, 0)
	described.Networks[program.Workload] = attachment{Aliases: []string{companionName}}
	described.Environment["MYCELVION_K18_PROGRAM"] = program.Workload
	at := func(port int) string { return fmt.Sprintf("%s-program:%d", program.Workload, port) }
	settings := map[string]string{
		"PROGRAM_ADDRESS": at(program.Program.Port),
		"PROGRAM_CALLERS": strings.Join(s.installation.Users(program.Workload), ","),
		"PROGRAM_HEALTH":  program.Program.Health,
	}
	var paths []string
	for _, path := range slices.Sorted(maps.Keys(program.Program.Paths)) {
		paths = append(paths, path+"="+at(program.Program.Paths[path]))
	}
	if len(paths) > 0 {
		settings["PROGRAM_PATHS"] = strings.Join(paths, ",")
	}
	if reached := s.installation.Reaches(program); len(reached) > 0 {
		settings["PROGRAM_REACHES"] = strings.Join(reached, ",")
		settings["PROGRAM_OUTBOUND_LISTEN"] = companionName + ":" + outboundPort
	}
	for name, value := range settings {
		described.Environment[setting(program, name)] = value
	}
	return described
}

// program returns the container of a program.
func (s *Stand) program(unit installation.Unit) service {
	given := unit.Program
	described := service{
		Image: given.Image, User: given.User, Command: given.Arguments, Environment: given.Environment,
		Temporary: temporary(given), ReadOnly: given.Writable == "", Dropped: []string{"ALL"},
		Security: []string{"no-new-privileges:true"}, Memory: fmt.Sprintf("%dm", given.Memory), Processes: 2048,
		Networks: map[string]attachment{unit.Workload: {}},
	}
	if given.Data != "" {
		described.Volumes = append(described.Volumes, volume{
			Type: "volume", Source: unit.Workload, Target: given.Data,
		})
	}
	if given.Files != "" {
		described.Volumes = append(described.Volumes, s.input(filesOf(unit), given.Files))
	}
	return described
}

// temporary returns the temporary directories of a program. They belong to its user. Without that they
// would belong to root, with the rights that the image gives to its own directory of this name.
func temporary(program *installation.Program) []string {
	user, group, _ := strings.Cut(program.User, ":")
	directories := slices.Clone(program.Temporary)
	for index := range directories {
		directories[index] += fmt.Sprintf(":uid=%s,gid=%s,mode=0700", user, group)
	}
	return directories
}

// filesOf returns where the stand keeps the files of a program.
func filesOf(unit installation.Unit) string {
	return "files/" + unit.Workload
}

// writeFiles writes the files of all programs. A program runs as a user of its own, so everyone can
// read them; they hold no secret.
func (s *Stand) writeFiles() error {
	for _, unit := range s.installation.Units {
		if unit.Program == nil {
			continue
		}
		for name, content := range unit.Program.Content {
			file := s.path(filesOf(unit), filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // see above
				return err
			}
			if err := os.WriteFile(file, content, 0o644); err != nil { //nolint:gosec // see above
				return err
			}
		}
	}
	return nil
}

// checkFiles lets every program say whether it understands its files. Nothing starts before all do.
func (s *Stand) checkFiles(ctx context.Context) error {
	var faults []error
	for _, unit := range s.installation.Units {
		if unit.Program == nil {
			continue
		}
		for _, command := range unit.Program.Checks {
			check := []string{"run", "--rm", "--no-deps", "-T", "--entrypoint", command[0], unit.Workload + "-program"}
			if err := s.compose(ctx, slices.Concat(check, command[1:])...); err != nil {
				faults = append(faults, fmt.Errorf("%s does not accept its files: %w", unit.Name, err))
			}
		}
	}
	return errors.Join(faults...)
}

// owner returns a container that gives the volume of a program to the user of the program and ends.
// The storage of a real installation does the same when it creates a volume.
func (s *Stand) owner(unit installation.Unit) service {
	return service{
		Image: databaseImage, User: "0:0", Entry: []string{"chown", unit.Program.User, "/data"},
		Volumes:     []volume{{Type: "volume", Source: unit.Workload, Target: "/data"}},
		NetworkMode: "none", ReadOnly: true, Dropped: []string{"ALL"}, Added: []string{"CHOWN"},
		Security: []string{"no-new-privileges:true"}, Memory: "64m", Processes: 8,
	}
}
