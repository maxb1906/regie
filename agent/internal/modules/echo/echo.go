// Package echo : module d'exemple, modèle pour les autres modules.
// Action "echo" : renvoie le payload ; action "sleep" : attend N secondes (tests d'annulation).
package echo

import (
	"encoding/json"
	"time"

	"github.com/maxb1906/regie/agent/internal/modules"
)

func init() {
	modules.Register("echo", func(j *modules.Job, action string, payload json.RawMessage) (modules.Result, error) {
		switch action {
		case "sleep":
			var p struct {
				Seconds int `json:"seconds"`
			}
			_ = json.Unmarshal(payload, &p)
			for i := 0; i < p.Seconds; i++ {
				select {
				case <-j.Done():
					return modules.Result{ExitCode: -1}, j.Err()
				case <-time.After(time.Second):
					j.Progressf("seconde %d/%d", i+1, p.Seconds)
				}
			}
			return modules.Result{Output: "terminé"}, nil
		default:
			j.Progress(string(payload))
			return modules.Result{Output: string(payload), Data: json.RawMessage(payload)}, nil
		}
	})
}
