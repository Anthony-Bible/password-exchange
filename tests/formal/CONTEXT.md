# Formal proofs

Machine-checked Lean 4 proofs about how password-exchange encrypts messages and file chunks.
This glossary fixes the words used in the proofs, their README and their reviews.

## Language

**Model**:
A hand-written Lean copy of one piece of Go behaviour. The proofs are about the model, not the Go code.
_Avoid_: spec, implementation, "the code"

**Covered file**:
A Go source file that a model copies. Each covered file has exactly one sync commit.
_Avoid_: source, target

**Sync commit**:
The git commit at which a model was last checked line by line against its covered file. A change to the covered file after that commit means the model may have drifted.
_Avoid_: baseline, pinned version

**Differential test**:
A Go test that checks the Go code produces the same bytes as the model on the deterministic parts (u32 encoding, AAD, frame layout, base64). It is the only mechanical link between a model and its covered file.
_Avoid_: conformance test, golden test

**Ideal AEAD (symbolic)**:
The security assumption the proofs rely on: opening succeeds only for exactly what was sealed, and a seal never collides across different nonces, messages or AADs. Real AES-256-GCM meets it only up to a small forgery probability, which is argued on paper and not proved.
_Avoid_: INT-CTXT, "AES-GCM is secure", perfect encryption

**Headline theorem**:
A theorem listed in the README as a claim about the system. Every headline theorem is in the axiom audit.
_Avoid_: lemma (lemmas are the helpers that headline theorems use)

**Axiom audit**:
The check that every headline theorem depends on no axioms beyond Lean's three standard ones (`propext`, `Classical.choice`, `Quot.sound`). No `sorry`, no user axioms, no compiler-trusting tactics.

**Break variant**:
A deliberately weakened copy of a model, together with a proved counterexample showing that the matching headline theorem is false for it. A break variant must build. That proves the original theorem depends on the feature that was removed.
_Avoid_: mutant, negative test, "must fail to build"

**Stream prefix**:
The bytes that streaming decryption has already written to the client when it stops. They may be non-empty even when decryption fails.

## Relationships

- A **Model** copies one or more **Covered files**. Each covered file has one **Sync commit**.
- A **Differential test** ties a **Model**'s deterministic encodings to its **Covered file**.
- A **Headline theorem** is about a **Model** and may assume **Ideal AEAD (symbolic)**.
- Each **Break variant** targets one **Headline theorem**.

## Example dialogue

> **Dev:** "The README says `truncate_rejected` is proved. Does that mean a truncated download never reaches the user?"
> **Reviewer:** "No. The theorem says decryption *returns an error*. The **stream prefix** that was already written can still reach the user. `stream_output_is_prefix` is the theorem that says what that prefix can contain."

## Flagged ambiguities

- "fails" for a break variant: the plan's verification section said break variants "fail to build". Resolved: a break variant **builds** and proves a counterexample. The original theorem would fail to build against it.
- "INT-CTXT" was used for the AEAD assumption. Resolved: the assumption is **Ideal AEAD (symbolic)**, which is stronger than INT-CTXT and also requires seals not to collide.
- Chunk index and total: the theorems assume `1 ≤ idx ≤ total < 2^32`. The Go code does not enforce the upper bound, and that gap is a finding.
