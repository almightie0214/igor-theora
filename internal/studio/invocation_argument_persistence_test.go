package studio

import (
	"encoding/json"
	"testing"
)

func argumentEvents(delta, complete string) (InvocationRequest, []InvocationEvent) {
	r := invocationFixture()
	r.Tools[0].Name = "process.run"
	e := invocationEvents()
	e[1].Content.Call.Name = "process.run"
	e[1].Content.Call.Arguments = json.RawMessage(complete)
	e = append(e[:1], append([]InvocationEvent{{Version: InvocationVersion, Invocation: r.ID, ID: "delta-1", Kind: "delta", Item: "item-1", Delta: delta}}, e[1:]...)...)
	for i := range e {
		e[i].Sequence = uint64(i)
	}
	return r, e
}

func TestInvocationArgumentsSurviveJSONPersistence(t *testing.T) {
	for _, args := range []string{
		`{"executable":"node.exe","args":["-e","values.filter(x=>x<3).join('&')"]}`,
		`{"executable":"cmd.exe","args":["/c","first && second"]}`,
		"{\"value\":\"한글\u2028다음\u2029줄\"}",
	} {
		r, events := argumentEvents(args, args)
		_, before, err := CanonicalInvocationEvidence(r, events)
		if err != nil {
			t.Fatal("original evidence", err)
		}
		raw, err := json.Marshal(events)
		if err != nil {
			t.Fatal(err)
		}
		var restored []InvocationEvent
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		_, after, err := CanonicalInvocationEvidence(r, restored)
		if err != nil || before != after {
			t.Fatalf("JSON roundtrip changed argument identity: %v", err)
		}
	}
}

func TestInvocationArgumentsEquivalentEncodingAndRealMismatch(t *testing.T) {
	for _, pair := range [][2]string{
		{`{"a":">","b":[1,"&"]}`, `{ "b": [1,"\u0026"], "a":"\u003e" }`},
		{`{"path":"a/b"}`, `{"path":"a\/b"}`},
	} {
		r, e := argumentEvents(pair[0], pair[1])
		if _, err := AssembleInvocation(r, e); err != nil {
			t.Fatal("equivalent arguments rejected", err)
		}
	}
	for _, pair := range [][2]string{
		{`{"value":">"}`, `{"value":"<"}`},
		{`{"n":9007199254740992}`, `{"n":9007199254740993}`},
		{`{"n":1}`, `{"n":1.0}`},
		{`{"a":1,"a":2}`, `{"a":2}`},
		{`{"a":1} {}`, `{"a":1}`},
		{`{"values":[1,2]}`, `{"values":[2,1]}`},
		{`{"a":`, `{"a":1}`},
	} {
		r, e := argumentEvents(pair[0], pair[1])
		if _, err := AssembleInvocation(r, e); err == nil {
			t.Fatalf("mismatched or ambiguous arguments accepted: %s / %s", pair[0], pair[1])
		}
	}
}

func TestInvocationTextDeltaRemainsExact(t *testing.T) {
	for _, text := range []string{"literal >", `literal \u003e`} {
		r, e := argumentEvents("literal >", `{}`)
		e[2].Content.Kind, e[2].Content.Text, e[2].Content.Call = "text", text, nil
		e[3].Terminal.Reason = "completed"
		_, err := AssembleInvocation(r, e)
		if (err == nil) != (text == "literal >") {
			t.Fatal("text comparison must remain byte-exact", text, err)
		}
	}
}
