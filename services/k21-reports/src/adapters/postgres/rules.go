// Rules in the database.

package postgres

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
)

// The statements about rules.
const (
	ruleColumns = "content, state, origin, version, since"
	inForce     = "SELECT " + ruleColumns + `,
  (SELECT count(*) FROM incident_rule a WHERE a.rule = rule.id || '@' || rule.version)
FROM rule WHERE state <> 'retired' ORDER BY id`
	latestRules = "SELECT DISTINCT ON (id) " + ruleColumns + " FROM rule ORDER BY id, version DESC"
	latestRule  = "SELECT " + ruleColumns + " FROM rule WHERE id = $1 ORDER BY version DESC LIMIT 1"
	// lockRules lets one change of rules follow the other; reading goes on.
	lockRules  = "LOCK TABLE rule IN SHARE ROW EXCLUSIVE MODE"
	retireRule = "UPDATE rule SET state = 'retired' WHERE id = $1 AND state <> 'retired'"
	beginRule  = `INSERT INTO rule (id, version, kind, content, state, origin, since)
VALUES ($1, $2, $3, $4, $5, $6, $7)`
)

// ruleOf reads a version of a rule from its row.
func ruleOf(row pgx.CollectableRow) (rules.InForce, error) {
	var found rules.InForce
	err := scanRule(row, &found)
	return found, err
}

// matchedRuleOf reads a version of a rule with the number of its incidents.
func matchedRuleOf(row pgx.CollectableRow) (rules.InForce, error) {
	var found rules.InForce
	err := scanRule(row, &found, &found.Matched)
	return found, err
}

// scanRule reads the columns of a rule, and further ones after them.
func scanRule(row pgx.CollectableRow, found *rules.InForce, further ...any) error {
	var content []byte
	var since time.Time
	columns := []any{&content, &found.State, &found.Origin, &found.Version, &since}
	if err := row.Scan(append(columns, further...)...); err != nil {
		return err
	}
	found.Since = wire.At(since)
	return json.Unmarshal(content, &found.Rule)
}

// RulesInForce implements desk.Records.
func (r *Records) RulesInForce(ctx context.Context) ([]rules.InForce, error) {
	var found []rules.InForce
	err := r.store.Read(ctx, func(tx pgx.Tx) (err error) {
		found, err = all(ctx, tx, matchedRuleOf, inForce)
		return err
	})
	return found, err
}

// Adopt brings the rules of an installation into force. Whatever changes is proven before; without the
// proof the rules stay as they are.
func (r *Records) Adopt(ctx context.Context, wanted []rules.Setting) error {
	return r.store.Write(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, lockRules); err != nil {
			return err
		}
		latest, err := all(ctx, tx, ruleOf, latestRules)
		if err != nil {
			return err
		}
		changes := rules.Revise(latest, wanted, time.Now())
		if len(changes) == 0 {
			return nil
		}
		return changeRules(ctx, tx, r.journal, changes)
	})
}

// LatestRule implements desk.Book.
func (b *book) LatestRule(ctx context.Context, id string) (*rules.InForce, error) {
	if _, err := b.tx.Exec(ctx, lockRules); err != nil {
		return nil, err
	}
	return one(ctx, b.tx, ruleOf, latestRule, id)
}

// BeginRule implements desk.Book.
func (b *book) BeginRule(ctx context.Context, begins rules.InForce) error {
	return changeRules(ctx, b.tx, b.journal, []rules.InForce{begins})
}

// changeRules proves versions that begin or retire, and then lets them.
func changeRules(ctx context.Context, tx pgx.Tx, proofs *journal.Journal, changes []rules.InForce) error {
	if err := proofs.Rules(ctx, changes); err != nil {
		return err
	}
	for _, each := range changes {
		if _, err := tx.Exec(ctx, retireRule, each.Rule.ID); err != nil {
			return err
		}
		if each.State == rules.Retired {
			continue
		}
		content, err := json.Marshal(each.Rule)
		if err != nil {
			return fmt.Errorf("rule %s: %w", each.Rule.ID, err)
		}
		_, err = tx.Exec(ctx, beginRule, each.Rule.ID, each.Version, string(each.Rule.Pattern.Kind), content,
			string(each.State), string(each.Origin), each.Since.Time)
		if err != nil {
			return err
		}
	}
	return nil
}
