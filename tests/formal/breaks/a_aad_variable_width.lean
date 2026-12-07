import PasswordExchange

/-!
# Break (a): AAD without a fixed-width index

Patched model: the index and total are written as decimal strings, so the
encoding is no longer length-delimited (`fmt.Sprintf("%d%d%s", idx, total, id)`).

This file must BUILD: it proves a concrete counterexample to `aad_injective` for
the patched encoding, which shows that theorem depends on the fixed-width u32 prefix.
-/
namespace PasswordExchange.BreakA
open PasswordExchange

def dec (n : Nat) : Bytes := (toString n).toList.map fun c => UInt8.ofNat c.toNat

def aadBroken (idx total : Nat) (fileID : Bytes) : Bytes := dec idx ++ dec total ++ fileID

/-- Chunk 1 of 11 and chunk 11 of 1 share an AAD ("111"), both well inside uint32. -/
theorem aadBroken_not_injective :
    ∃ i t f i' t' f', i < 2^32 ∧ t < 2^32 ∧ i' < 2^32 ∧ t' < 2^32 ∧
      (i, t, f) ≠ (i', t', f') ∧ aadBroken i t f = aadBroken i' t' f' :=
  ⟨1, 11, [], 11, 1, [], by decide, by decide, by decide, by decide, by decide, by decide⟩

/-- The real encoding separates the same pair. -/
example : aad 1 11 [] ≠ aad 11 1 [] := by decide

end PasswordExchange.BreakA

#print axioms PasswordExchange.BreakA.aadBroken_not_injective
