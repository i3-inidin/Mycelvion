// Tests of what the schema says about actions.

package policy

import "testing"

func TestModeOfAnAction(t *testing.T) {
	schema := shipped(t).Schema
	for action, mode := range map[string]string{
		"read": "read", "write": "write", "change": "change", "delete": "delete", "disclose": "disclose",
		"mail.send": "write", "package.write": "write", "package.change": "change", "package.delete": "delete",
		"personal.read": "read", "personal.write": "write", "model.use": "read", "agent.request": "disclose",
		// Nobody can delegate these.
		"payment.approve": "", "action.approve": "", "halt.release": "", "audit.read": "", "notify.broadcast": "",
		"execute": "", "browse": "",
	} {
		if found := schema.Mode(action); found != mode {
			t.Errorf("%s: %q", action, found)
		}
	}
	for action, typed := range map[string]bool{
		"mail.send": true, "package.change": true, "payment.approve": false, "write": false, "model.use": false,
	} {
		if schema.IsTyped(action) != typed {
			t.Errorf("%s: %t", action, !typed)
		}
	}
}
