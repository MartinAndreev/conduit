package plugins

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const (
	fakeDatabaseEnv  = "CONDUIT_TEST_FAKE_DATABASE"
	fakeDatabaseID   = "acme.database"
	databaseManifest = `{"schema_version":2,"id":"acme.database","name":"Database","version":"1.0.0","execution":"trusted-process",
	"backend":{"transport":"stdio_jsonrpc","command":%s,"args":["-test.run=^TestHelperFakeDatabase$"],
		"env_passthrough":["CONDUIT_TEST_FAKE_DATABASE"],
		"methods":[{"name":"db.query","access":"read"},{"name":"db.execute","access":"write"},{"name":"db.state","access":"read"}],
		"connections":{"allow_write_toggle":true,"fields":[
			{"id":"host","label":"Host","type":"text","required":true},
			{"id":"password","label":"Password","type":"secret","required":true}]}},
	"contributes":{"tools":[
		{"name":"query","description":"Reads rows.","access":"read","method":"db.query","input_schema":{"type":"object"}},
		{"name":"execute","description":"Runs SQL.","access":"write","method":"db.execute","input_schema":{"type":"object"}}]}}`
)

func fakeDatabaseManifest() string {
	command, _ := json.Marshal(os.Args[0])
	return fmt.Sprintf(databaseManifest, command)
}

// TestHelperFakeDatabase is not a test: it plays a plugin for databases. It
// adds everything that it executes to the file in fakeDatabaseEnv.
func TestHelperFakeDatabase(t *testing.T) {
	log := os.Getenv(fakeDatabaseEnv)
	if log == "" {
		return
	}
	type connection struct {
		ID     string         `json:"id"`
		Name   string         `json:"name"`
		Fields map[string]any `json:"fields"`
		Access string         `json:"access"`
	}
	open := map[string]connection{}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil || request.ID == nil {
			continue
		}
		var target connection
		_ = json.Unmarshal(request.Params, &target)
		answer := map[string]any{"jsonrpc": "2.0", "id": *request.ID, "result": map[string]any{}}
		switch request.Method {
		case "connections.open":
			open[target.ID] = target
		case "connections.close":
			delete(open, target.ID)
		case "db.state":
			state := []string{}
			for _, c := range open {
				state = append(state, fmt.Sprintf("%s %s %v %v", c.Name, c.Access, c.Fields["host"], c.Fields["password"]))
			}
			answer["result"] = map[string]any{"open": state, "inherited": strings.Join(append(os.Environ(), os.Args...), " ")}
		case "db.query":
			answer["result"] = map[string]any{"rows": []any{request.Params}}
		case "db.execute":
			file, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			_, _ = file.Write(append(request.Params, '\n'))
			_ = file.Close()
			answer["result"] = map[string]any{"changed": 1}
		}
		raw, _ := json.Marshal(answer)
		fmt.Println(string(raw))
	}
	os.Exit(0)
}
