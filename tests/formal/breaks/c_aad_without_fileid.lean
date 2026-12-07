import PasswordExchange

/-!
# Break (c): file ID left out of the AAD

Patched model: `aadC idx total = u32be idx ‖ u32be total`, used both when
sealing and when opening.

This file must BUILD: it proves that, for every ideal AEAD, a frame sealed as
chunk 1 of 1 of file `fid'`, spliced into file `fid ≠ fid'` under the same key,
decrypts successfully under the patched model, while the real model rejects the
same splice (`splice_rejected`). So `splice_rejected` depends on the file ID
being in the AAD. A concrete toy instance follows.
-/
namespace PasswordExchange.BreakC
open PasswordExchange

variable (A : IdealAEAD)

def aadC (idx total : Nat) : Bytes := u32be idx ++ u32be total

def decryptLoopC (key : Bytes) (total maxFrame : Nat) :
    Nat → Nat → Bytes → Bytes × Except FileErr Unit
  | _, count, [] => ([], if count = total then .ok () else .error .countMismatch)
  | 0, _, _ :: _ => ([], .error .malformed)
  | fuel + 1, count, a :: b :: c :: d :: rest =>
    let size := u32val a b c d
    if size = 0 ∨ maxFrame < size then ([], .error .malformed)
    else if total < count + 1 then ([], .error .countMismatch)
    else if rest.length < size then ([], .error .malformed)
    else
      let body := rest.take size
      if body.length < 28 then ([], .error .malformed)
      else match A.Open key (body.take 12) (body.drop 12) (aadC (count + 1) total) with
        | none => ([], .error .malformed)
        | some pt =>
          let r := decryptLoopC key total maxFrame fuel (count + 1) (rest.drop size)
          (pt ++ r.1, r.2)
  | _ + 1, _, _ => ([], .error .malformed)

/-- The patched `DecryptFileStream`; `fileID` is accepted and ignored, as the AAD no longer uses it. -/
def decryptStreamC (key _fileID : Bytes) (total maxFrame : Nat) (input : Bytes) :
    Bytes × Except FileErr Unit :=
  if key.length ≠ 32 then ([], .error .invalidKeyLength)
  else decryptLoopC A key total maxFrame input.length 0 input

theorem splice_accepted (key fid fid' n d : Bytes) (maxFrame : Nat) (hdiff : fid' ≠ fid)
    (hk : key.length = 32) (hn : n.length = 12)
    (hfit : 12 + (A.Seal key n d (aadC 1 1)).length ≤ maxFrame)
    (hfit' : 12 + (A.Seal key n d (aad 1 1 fid')).length < 2^32)
    (hmax : maxFrame < 2^32) :
    -- the real model rejects a frame of `fid'` spliced into `fid` ...
    (∃ e, (decryptStream A key fid 1 maxFrame
        (encodeFrame (n ++ A.Seal key n d (aad 1 1 fid')))).2 = .error e) ∧
    -- ... the patched model, sealing with `aadC`, accepts it
    decryptStreamC A key fid 1 maxFrame (encodeFrame (n ++ A.Seal key n d (aadC 1 1))) =
      (d, .ok ()) := by
  have ht := A.tag_len key n d (aad 1 1 fid')
  have htC := A.tag_len key n d (aadC 1 1)
  have hopen := A.open_seal key n d (aadC 1 1)
  refine ⟨?_, ?_⟩
  · have := splice_rejected A key fid fid' 1 maxFrame 1 1 hdiff [] []
      (encodeFrame (n ++ A.Seal key n d (aad 1 1 fid'))) d (by simp) (by simp)
      ⟨n, hn, rfl⟩ ⟨_, rfl, by simp [hn]; omega, by simp [hn]; omega⟩
    simpa using this
  · generalize hs : A.Seal key n d (aadC 1 1) = s at htC hfit hopen ⊢
    have hbt : (n ++ s).take 12 = n := List.take_left' hn
    have hbd : (n ++ s).drop 12 = s := List.drop_left' hn
    have hbl : (n ++ s).length = 12 + s.length := by simp [hn]
    generalize n ++ s = body at hbt hbd hbl ⊢
    have hL : body.length < 2^32 := by omega
    have c1 : ¬ (body.length = 0 ∨ maxFrame < body.length) := by omega
    have c3 : ¬ body.length < body.length := Nat.lt_irrefl _
    have c4 : ¬ body.length < 28 := by omega
    simp only [decryptStreamC, hk, ne_eq, not_true_eq_false, ite_false, encodeFrame, u32be,
      List.cons_append, List.nil_append, List.length_cons, decryptLoopC, u32val_u32be hL,
      c1, c3, c4, List.take_length, List.drop_length, hbt, hbd, hopen, List.append_nil]
    simp

/-- Concretely, with the toy AEAD: a frame of file "c35" opens inside file "c34". -/
example : decryptStreamC toyAEAD toyKey toyFileID 1 4096
    (encodeFrame (toyNonce ++ toySeal toyKey toyNonce [9] (aadC 1 1))) = ([9], .ok ()) := by
  have h := splice_accepted toyAEAD toyKey toyFileID [99, 51, 53] toyNonce [9] 4096
    (by decide) (by decide) (by decide)
    (by simp [toyAEAD, toySeal, esc_length, aadC, toyKey, toyNonce])
    (by simp [toyAEAD, toySeal, esc_length, aad, toyKey, toyNonce])
    (by decide)
  exact h.2

end PasswordExchange.BreakC

#print axioms PasswordExchange.BreakC.splice_accepted
