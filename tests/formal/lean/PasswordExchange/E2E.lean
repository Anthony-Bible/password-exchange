import PasswordExchange.AEAD

/-!
# Browser end-to-end scheme

Model of `encryptText` / `decryptText` in `app/templates/assets/js/e2e-encrypt.js`:
the same AEAD construction as the message scheme (random IV, no AAD) with a
different wire encoding:

    wire = b64url(iv) "." b64url(ct ‖ tag)

The JS base64url codec (`btoa`/`atob` with `-_` substitution and stripped
padding) is *not* modelled byte for byte. It is abstracted as any codec whose
decoder inverts its encoder and whose output never contains `.`; this file is
therefore not linked to the JS by differential vectors.
-/
namespace PasswordExchange

structure UrlCodec where
  enc : Bytes → Bytes
  dec : Bytes → Option Bytes
  dec_enc : ∀ b, dec (enc b) = some b
  enc_no_dot : ∀ b, (46 : UInt8) ∉ enc b
  enc_ne_nil : ∀ b, b ≠ [] → enc b ≠ []

def dot : UInt8 := 46

/-- `String.prototype.split('.')`. -/
def splitDot : Bytes → List Bytes
  | [] => [[]]
  | c :: cs =>
    if c = dot then [] :: splitDot cs
    else match splitDot cs with
      | p :: ps => (c :: p) :: ps
      | [] => [[c]]

theorem splitDot_app (x y : Bytes) (hx : dot ∉ x) : splitDot (x ++ dot :: y) = x :: splitDot y := by
  induction x with
  | nil => simp [splitDot]
  | cons c cs ih =>
    have hc : c ≠ dot := fun h => hx (by simp [h])
    have hcs : dot ∉ cs := fun h => hx (by simp [h])
    simp [splitDot, hc, ih hcs]

theorem splitDot_nodot (y : Bytes) (hy : dot ∉ y) : splitDot y = [y] := by
  induction y with
  | nil => rfl
  | cons c cs ih =>
    have hc : c ≠ dot := fun h => hy (by simp [h])
    have hcs : dot ∉ cs := fun h => hy (by simp [h])
    simp [splitDot, hc, ih hcs]

theorem seal_ne_nil (A : IdealAEAD) (k n m a : Bytes) : A.Seal k n m a ≠ [] := by
  intro h
  have := A.tag_len k n m a
  rw [h] at this
  simp at this

variable (A : IdealAEAD) (C : UrlCodec)

def e2eEncrypt (key iv m : Bytes) : Bytes :=
  C.enc iv ++ [dot] ++ C.enc (A.Seal key iv m [])

/-- `decryptText`: `none` models a thrown error. Parts after the second are ignored,
as `const [ivPart, cipherPart] = s.split('.')` does. -/
def e2eDecrypt (key wire : Bytes) : Option Bytes :=
  match splitDot wire with
  | ivP :: cP :: _ =>
    if ivP = [] ∨ cP = [] then none
    else do
      let iv ← C.dec ivP
      let c ← C.dec cP
      A.Open key iv c []
  | _ => none

theorem e2e_roundtrip (key iv m : Bytes) (hiv : iv ≠ []) :
    e2eDecrypt A C key (e2eEncrypt A C key iv m) = some m := by
  have hs : splitDot (e2eEncrypt A C key iv m) = [C.enc iv, C.enc (A.Seal key iv m [])] := by
    unfold e2eEncrypt
    rw [List.append_assoc, List.singleton_append, splitDot_app _ _ (C.enc_no_dot _),
      splitDot_nodot _ (C.enc_no_dot _)]
  unfold e2eDecrypt
  rw [hs]
  simp [C.enc_ne_nil _ hiv, C.enc_ne_nil _ (seal_ne_nil A _ _ _ _), C.dec_enc, A.open_seal]

theorem e2e_only_genuine_accepted (key wire m : Bytes) (h : e2eDecrypt A C key wire = some m) :
    ∃ ivP cP rest iv c, splitDot wire = ivP :: cP :: rest ∧
      C.dec ivP = some iv ∧ C.dec cP = some c ∧ c = A.Seal key iv m [] := by
  unfold e2eDecrypt at h
  split at h
  next ivP cP rest hsplit =>
    split at h
    · cases h
    cases hiv : C.dec ivP with
    | none => simp [hiv] at h
    | some iv =>
      cases hc : C.dec cP with
      | none => simp [hiv, hc] at h
      | some c =>
        simp only [hiv, hc, Option.bind_eq_bind, Option.bind_some] at h
        exact ⟨ivP, cP, rest, iv, c, hsplit, hiv, hc, A.open_some _ _ _ _ _ h⟩
  next => cases h

/-- Wire malleability: anything after a second `.` is ignored, so many wire
strings decrypt to the same message. -/
theorem e2e_trailing_parts_ignored (key iv m junk : Bytes) (hiv : iv ≠ []) :
    e2eDecrypt A C key (e2eEncrypt A C key iv m ++ [dot] ++ junk) = some m := by
  have hs : splitDot (e2eEncrypt A C key iv m ++ [dot] ++ junk) =
      C.enc iv :: C.enc (A.Seal key iv m []) :: splitDot junk := by
    unfold e2eEncrypt
    simp only [List.append_assoc, List.singleton_append, List.cons_append]
    rw [splitDot_app _ _ (C.enc_no_dot _)]
    simp only [List.nil_append]
    rw [splitDot_app _ _ (C.enc_no_dot _)]
  unfold e2eDecrypt
  rw [hs]
  simp [C.enc_ne_nil _ hiv, C.enc_ne_nil _ (seal_ne_nil A _ _ _ _), C.dec_enc, A.open_seal]

end PasswordExchange
