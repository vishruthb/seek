package compose

import "testing"

// Excerpts about another subject cannot be fixed block by block: the whole
// answer goes, and the reader is told nothing on the subject was found.
func TestVerifyClearsAnswerThatIsOffSubject(t *testing.T) {
	answer, _ := planAndVerify(t, basePlan, `{"on_subject":false,"blocks":[],"answers_question":"no","gap":""}`)
	if !answer.Empty() || len(answer.Blocks) != 0 || len(answer.Sources) != 0 {
		t.Fatalf("an off-subject answer should be cleared: %+v", answer.Blocks)
	}
	if !answer.Check.Verified || answer.Check.Removed == 0 {
		t.Errorf("check = %+v", answer.Check)
	}
	if answer.Gap == "" {
		t.Error("an emptied answer must say why")
	}
	if !hasNote(answer, "different subject") {
		t.Errorf("notes = %q", answer.Check.Notes)
	}
}

// A verifier that omits the field, or confirms the subject, changes nothing.
func TestVerifyKeepsAnswerThatIsOnSubject(t *testing.T) {
	for _, reply := range []string{
		`{"blocks":[],"answers_question":"yes","gap":""}`,
		`{"on_subject":true,"blocks":[],"answers_question":"partly","gap":""}`,
	} {
		answer, _ := planAndVerify(t, basePlan, reply)
		if answer.Empty() || answer.Check.Removed != 0 {
			t.Errorf("reply %s should leave the answer intact: %+v", reply, answer.Check)
		}
	}
}
