import PasswordExchange

/-!
# Break (b): no frame-count check

Patched model: `decryptLoop` with both count checks removed (no `count+1 >
TotalChunks` check per frame, no `count = TotalChunks` check at end of stream).

This file must BUILD: it proves that, for every ideal AEAD, the first frame of a
genuine two-chunk file, on its own, decrypts successfully under the patched
model, while the real model rejects that same input (`truncate_rejected`). So
`truncate_rejected` depends on the count check. A concrete toy instance follows.
-/
namespace PasswordExchange.BreakB
open PasswordExchange

variable (A : IdealAEAD)

def decryptLoopB (key fileID : Bytes) (total maxFrame : Nat) :
    Nat → Nat → Bytes → Bytes × Except FileErr Unit
  | _, _, [] => ([], .ok ())
  | 0, _, _ :: _ => ([], .error .malformed)
  | fuel + 1, count, a :: b :: c :: d :: rest =>
    let size := u32val a b c d
    if size = 0 ∨ maxFrame < size then ([], .error .malformed)
    else if rest.length < size then ([], .error .malformed)
    else
      let body := rest.take size
      if body.length < 28 then ([], .error .malformed)
      else match A.Open key (body.take 12) (body.drop 12) (aad (count + 1) total fileID) with
        | none => ([], .error .malformed)
        | some pt =>
          let r := decryptLoopB key fileID total maxFrame fuel (count + 1) (rest.drop size)
          (pt ++ r.1, r.2)
  | _ + 1, _, _ => ([], .error .malformed)

def decryptStreamB (key fileID : Bytes) (total maxFrame : Nat) (input : Bytes) :
    Bytes × Except FileErr Unit :=
  if key.length ≠ 32 then ([], .error .invalidKeyLength)
  else decryptLoopB A key fileID total maxFrame input.length 0 input

theorem truncation_accepted (key fileID n1 d1 n2 d2 : Bytes) (maxFrame : Nat)
    (hk : key.length = 32) (hn1 : n1.length = 12) (hn2 : n2.length = 12)
    (hfit1 : 12 + (A.Seal key n1 d1 (aad 1 2 fileID)).length ≤ maxFrame)
    (hfit2 : 12 + (A.Seal key n2 d2 (aad 2 2 fileID)).length < 2^32)
    (hmax : maxFrame < 2^32) :
    -- the first frame alone is a strict prefix of the genuine two-chunk upload
    (∃ tail, (sealFrames A key fileID 2 1 [(n1, d1), (n2, d2)]).flatten =
      encodeFrame (n1 ++ A.Seal key n1 d1 (aad 1 2 fileID)) ++ tail ∧ tail ≠ []) ∧
    -- the real model rejects it ...
    (∃ e, (decryptStream A key fileID 2 maxFrame
      (encodeFrame (n1 ++ A.Seal key n1 d1 (aad 1 2 fileID)))).2 = .error e) ∧
    -- ... the patched model accepts it, returning only the first chunk
    decryptStreamB A key fileID 2 maxFrame
      (encodeFrame (n1 ++ A.Seal key n1 d1 (aad 1 2 fileID))) = (d1, .ok ()) := by
  have ht1 := A.tag_len key n1 d1 (aad 1 2 fileID)
  have ht2 := A.tag_len key n2 d2 (aad 2 2 fileID)
  have hopen := A.open_seal key n1 d1 (aad 1 2 fileID)
  generalize hfile : sealFrames A key fileID 2 1 [(n1, d1), (n2, d2)] = file
  generalize hcut : encodeFrame (n1 ++ A.Seal key n1 d1 (aad 1 2 fileID)) = cut
  have hfile' : file = [cut, encodeFrame (n2 ++ A.Seal key n2 d2 (aad 2 2 fileID))] := by
    rw [← hfile, ← hcut]; rfl
  have htail : file.flatten = cut ++ encodeFrame (n2 ++ A.Seal key n2 d2 (aad 2 2 fileID)) := by
    simp [hfile']
  refine ⟨⟨_, htail, by simp [encodeFrame, u32be]⟩, ?_, ?_⟩
  · have hch : Chain A key fileID 2 1 file [d1, d2] :=
      hfile' ▸ Chain.cons ⟨n1, hn1, hcut.symm⟩ (Chain.cons ⟨n2, hn2, rfl⟩ (Chain.nil _))
    have hwf : ∀ f ∈ file, WellFormed f := by
      intro f hf
      simp only [hfile', List.mem_cons, List.not_mem_nil, or_false] at hf
      rcases hf with rfl | rfl
      · exact ⟨_, hcut.symm, by simp [hn1]; omega, by simp [hn1]; omega⟩
      · exact ⟨_, rfl, by simp [hn2]; omega, by simp [hn2]; omega⟩
    exact truncate_rejected A key fileID cut _ 2 maxFrame file [d1, d2] hch (by simp [hfile']) hwf htail
      (by simp [encodeFrame, u32be])
  · rw [← hcut]
    generalize hs : A.Seal key n1 d1 (aad 1 2 fileID) = s at ht1 hfit1 hopen ⊢
    have hbt : (n1 ++ s).take 12 = n1 := List.take_left' hn1
    have hbd : (n1 ++ s).drop 12 = s := List.drop_left' hn1
    have hbl : (n1 ++ s).length = 12 + s.length := by simp [hn1]
    generalize n1 ++ s = body at hbt hbd hbl ⊢
    have hL : body.length < 2^32 := by omega
    have c1 : ¬ (body.length = 0 ∨ maxFrame < body.length) := by omega
    have c3 : ¬ body.length < body.length := Nat.lt_irrefl _
    have c4 : ¬ body.length < 28 := by omega
    simp only [decryptStreamB, hk, ne_eq, not_true_eq_false, ite_false, encodeFrame, u32be,
      List.cons_append, List.nil_append, List.length_cons, decryptLoopB, u32val_u32be hL,
      c1, c3, c4, List.take_length, List.drop_length, hbt, hbd, hopen, List.append_nil]

/-- Concretely, with the toy AEAD: chunk 1 of 2, alone, is accepted. -/
example : decryptStreamB toyAEAD toyKey toyFileID 2 4096
    (encodeFrame (toyNonce ++ toySeal toyKey toyNonce [1, 2] (aad 1 2 toyFileID))) =
      ([1, 2], .ok ()) := by
  have h := truncation_accepted toyAEAD toyKey toyFileID toyNonce [1, 2] toyNonce [3] 4096
    (by decide) (by decide) (by decide)
    (by simp [toyAEAD, toySeal, esc_length, aad, toyKey, toyNonce, toyFileID])
    (by simp [toyAEAD, toySeal, esc_length, aad, toyKey, toyNonce, toyFileID])
    (by decide)
  exact h.2.2

end PasswordExchange.BreakB

#print axioms PasswordExchange.BreakB.truncation_accepted
