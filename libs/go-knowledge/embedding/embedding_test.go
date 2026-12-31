// Tests of the client of the model gateway, with a stand-in for K10 that keeps its contract.

package embedding_test

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/embedding"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/knowledgetest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
)

func TestTextsGetTheirVectors(t *testing.T) {
	kernel := trusttest.New(t)
	gateway := knowledgetest.StartModels(t, kernel)
	person := callctx.Token{Subject: "p-01h2xcejqtf2nbrexx3vqjhp41", Area: "sales"}
	provider := embedding.Provider(gateway.Settings["K10_ADDRESS"])
	calls := kernel.Client("k09", provider, kernel.Issuer.Session(person))
	models, texts := embedding.New(calls, servicetest.Catalogue(t, "k09")), []string{"Trips are free.", "Free trips"}
	made, err := models.Embed(servicetest.Run(t), "", "internal", texts)
	if err != nil {
		t.Fatal(err)
	}
	if made.Model != knowledgetest.Model || len(made.Each) != 2 || slices.Equal(made.Each[0], made.Each[1]) {
		t.Errorf("the vectors are of %s: %d", made.Model, len(made.Each))
	}
	asked := gateway.Asked()
	if len(asked) != 1 || asked[0].Class != "internal" || asked[0].Model != "" ||
		!slices.Equal(asked[0].Texts, texts) || asked[0].Call.Token.Subject != person.Subject {
		t.Errorf("the gateway was asked %+v", asked)
	}
	for code, change := range map[string]func(){
		"k09.forbidden.denied":     func() { gateway.Refuse("internal") },
		"k09.unavailable.provider": func() { gateway.Fail("unavailable.provider") },
		"k09.halted.provider":      func() { gateway.Fail("halted.halt") },
	} {
		gateway.Refuse()
		gateway.Fail("")
		change()
		_, err := models.Embed(servicetest.Run(t), knowledgetest.Model, "internal", texts)
		if found, known := problem.As(err); !known || found.Code != code {
			t.Errorf("instead of %s: %v", code, err)
		}
	}
}
