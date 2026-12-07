import PasswordExchange.AEAD
import PasswordExchange.FileAAD
import PasswordExchange.FileFrame

/-!
# File scheme

Model of `EncryptChunk` and `DecryptFileStream`
(`app/internal/domains/message/adapters/secondary/crypto/file_encryption.go`).

`decryptStream` returns `(written, result)`: the bytes handed to `dst` and the
final error or success. Before any frame, a total of 2^32 or more is refused
(`ErrChunkPositionOutOfRange`), then the key length is checked. Then, in Go's
order, per frame:

1. read the 4-byte prefix (none left: end of stream; 1–3 bytes: malformed);
2. size = 0 or size > maxFrameSize: malformed;
3. count+1 > TotalChunks: count mismatch;
4. fewer than size bytes left: malformed;
5. body < 12 + 16 bytes: malformed;
6. open with AAD (fileID, count+1, TotalChunks): fail → malformed. Go builds it
   with the checked `chunkAAD`, whose range check cannot fail here: 1 ≤ count+1,
   step 3 gives count+1 ≤ TotalChunks, and the entry check gives TotalChunks < 2^32.
   So the model uses the raw `aad`;
7. write the plaintext, then continue.

At end of stream, count ≠ TotalChunks is a count mismatch.

Not modelled: context cancellation, I/O and write errors (the model's input is the
whole stored object), `TotalChunks < 0` (`total : Nat`), and the 32-bit-platform
`size > MaxInt` guard. `maxFrame` is the already-resolved limit; `effectiveMaxFrame`
mirrors the `MaxFrameSize <= 0 → default` fallback.

Recursion is on an explicit `fuel` that `decryptStream` sets to the input length.
Each frame consumes at least 5 bytes, so any fuel ≥ the input length gives the
same answer and the `fuel = 0` branch is never reached (`decryptLoop_fuel_irrelevant`).
-/
namespace PasswordExchange

inductive FileErr where
  | invalidKeyLength
  | malformed
  | countMismatch
  | positionOutOfRange
  deriving DecidableEq, Repr

def defaultMaxFrame : Nat := 100 * 1024 * 1024 + 28

def effectiveMaxFrame (m : Int) : Nat := if m ≤ 0 then defaultMaxFrame else m.toNat

variable (A : IdealAEAD)

/-- `EncryptChunk` with the given nonce. As in Go, the position is checked
(by `chunkAAD`) before the key. -/
def encryptChunk (key nonce data : Bytes) (idx total : Nat) (fileID : Bytes) :
    Except FileErr Bytes :=
  match chunkAAD idx total fileID with
  | none => .error .positionOutOfRange
  | some a =>
    if key.length ≠ 32 then .error .invalidKeyLength
    else .ok (encodeFrame (nonce ++ A.Seal key nonce data a))

/-- The honest upload: chunk `i` (1-based) of `cs = [(nonce, data), …]`, in order. -/
def sealFrames (key fileID : Bytes) (total : Nat) : Nat → List (Bytes × Bytes) → List Bytes
  | _, [] => []
  | i, (n, d) :: cs =>
    encodeFrame (n ++ A.Seal key n d (aad i total fileID)) :: sealFrames key fileID total (i + 1) cs

/-- The honest upload of `cs`, one `EncryptChunk` per chunk. Chunk 1 already
fails the position check when there are 2^32 or more chunks. -/
def encryptFile (key fileID : Bytes) (cs : List (Bytes × Bytes)) : Except FileErr Bytes :=
  if 2^32 ≤ cs.length then .error .positionOutOfRange
  else if key.length ≠ 32 then .error .invalidKeyLength
  else .ok (sealFrames A key fileID cs.length 1 cs).flatten

def decryptLoop (key fileID : Bytes) (total maxFrame : Nat) :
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
      else match A.Open key (body.take 12) (body.drop 12) (aad (count + 1) total fileID) with
        | none => ([], .error .malformed)
        | some pt =>
          let r := decryptLoop key fileID total maxFrame fuel (count + 1) (rest.drop size)
          (pt ++ r.1, r.2)
  | _ + 1, _, _ => ([], .error .malformed)

/-- `DecryptFileStream`. -/
def decryptStream (key fileID : Bytes) (total maxFrame : Nat) (input : Bytes) :
    Bytes × Except FileErr Unit :=
  if 2^32 ≤ total then ([], .error .positionOutOfRange)
  else if key.length ≠ 32 then ([], .error .invalidKeyLength)
  else decryptLoop A key fileID total maxFrame input.length 0 input

/-- Fuel is an artefact of the model: any amount ≥ the input length agrees. -/
theorem decryptLoop_fuel_irrelevant (key fileID : Bytes) (total maxFrame : Nat)
    (fuel fuel' count : Nat) (input : Bytes)
    (h : input.length ≤ fuel) (h' : input.length ≤ fuel') :
    decryptLoop A key fileID total maxFrame fuel count input =
      decryptLoop A key fileID total maxFrame fuel' count input := by
  induction fuel generalizing fuel' count input with
  | zero =>
    cases input with
    | nil => cases fuel' <;> simp [decryptLoop]
    | cons _ _ => simp at h
  | succ f ih =>
    cases fuel' with
    | zero =>
      cases input with
      | nil => simp [decryptLoop]
      | cons _ _ => simp at h'
    | succ f' =>
      rcases input with _ | ⟨a, _ | ⟨b, _ | ⟨c, _ | ⟨d, rest⟩⟩⟩⟩
      · simp [decryptLoop]
      · simp [decryptLoop]
      · simp [decryptLoop]
      · simp [decryptLoop]
      · have e := ih f' (count + 1) (rest.drop (u32val a b c d))
          (by simp at h ⊢; omega) (by simp at h' ⊢; omega)
        simp only [decryptLoop, e]

/-- `frame` is a genuine seal of `pt` under `key` for chunk `idx` of `total` in `fileID`. -/
def SealedFrame (key fileID : Bytes) (idx total : Nat) (pt frame : Bytes) : Prop :=
  ∃ nonce, nonce.length = 12 ∧ frame = encodeFrame (nonce ++ A.Seal key nonce pt (aad idx total fileID))

/-- `fs` are genuine frames for consecutive chunk indices starting at `idx`, with plaintexts `pts`. -/
inductive Chain (key fileID : Bytes) (total : Nat) : Nat → List Bytes → List Bytes → Prop
  | nil (idx : Nat) : Chain key fileID total idx [] []
  | cons {idx : Nat} {f pt : Bytes} {fs pts : List Bytes} :
      SealedFrame A key fileID idx total pt f →
      Chain key fileID total (idx + 1) fs pts →
      Chain key fileID total idx (f :: fs) (pt :: pts)

/-- The `j`-th frame of a `Chain` starting at `idx` is sealed for index `idx + j`. -/
theorem chain_get {key fileID : Bytes} {total idx : Nat} {fs pts : List Bytes}
    (hc : Chain A key fileID total idx fs pts) :
    ∀ j (hj : j < fs.length), ∃ pt, SealedFrame A key fileID (idx + j) total pt fs[j] := by
  induction hc with
  | nil => intro j hj; simp at hj
  | cons hs _ ih =>
    intro j hj
    cases j with
    | zero => exact ⟨_, by simpa using hs⟩
    | succ j =>
      obtain ⟨pt, hpt⟩ := ih j (by simpa using hj)
      exact ⟨pt, by simpa [Nat.add_assoc, Nat.add_comm 1 j] using hpt⟩

theorem encodeFrame_inj {x y : Bytes} (h : encodeFrame x = encodeFrame y) : x = y := by
  unfold encodeFrame at h
  exact (List.append_inj h (by simp)).2

/-- A frame sealed under one key is "for" exactly one AAD: the AEAD binds the
frame to its (index, total, file ID). -/
theorem sealed_aad_eq {key fid fid' f pt pt' : Bytes} {i t i' t' : Nat}
    (h1 : SealedFrame A key fid i t pt f) (h2 : SealedFrame A key fid' i' t' pt' f) :
    aad i t fid = aad i' t' fid' := by
  obtain ⟨n1, hn1, rfl⟩ := h1
  obtain ⟨n2, hn2, h⟩ := h2
  have hx := encodeFrame_inj h
  obtain ⟨rfl, hs⟩ := List.append_inj hx (by rw [hn1, hn2])
  exact (A.seal_inj _ _ _ _ _ _ hs).2

/-- One decryption step, read off the definition: either nothing is written and
an error is returned, or the frame opened and decryption continues. -/
theorem loop_step (key fileID : Bytes) (total maxFrame f count : Nat) (a b c d : UInt8)
    (rest : Bytes) :
    (∃ e, decryptLoop A key fileID total maxFrame (f + 1) count (a :: b :: c :: d :: rest) =
      ([], .error e)) ∨
    (∃ pt, count + 1 ≤ total ∧ 0 < u32val a b c d ∧ u32val a b c d ≤ rest.length ∧
      28 ≤ u32val a b c d ∧
      A.Open key ((rest.take (u32val a b c d)).take 12) ((rest.take (u32val a b c d)).drop 12)
        (aad (count + 1) total fileID) = some pt ∧
      decryptLoop A key fileID total maxFrame (f + 1) count (a :: b :: c :: d :: rest) =
        (pt ++ (decryptLoop A key fileID total maxFrame f (count + 1)
            (rest.drop (u32val a b c d))).1,
         (decryptLoop A key fileID total maxFrame f (count + 1) (rest.drop (u32val a b c d))).2)) := by
  simp only [decryptLoop]
  split
  next => exact Or.inl ⟨_, rfl⟩
  next h1 =>
    split
    next => exact Or.inl ⟨_, rfl⟩
    next h2 =>
      split
      next => exact Or.inl ⟨_, rfl⟩
      next h3 =>
        split
        next => exact Or.inl ⟨_, rfl⟩
        next h4 =>
          split
          next => exact Or.inl ⟨_, rfl⟩
          next pt hopen =>
            simp only [List.length_take] at h4
            exact Or.inr ⟨pt, by omega, by omega, by omega, by omega, hopen, rfl⟩

/-- The invariant behind (10b), for the loop from any position. -/
theorem loop_prefix (key fileID : Bytes) (total maxFrame : Nat) :
    ∀ fuel count input, ∃ fs pts rest,
      Chain A key fileID total (count + 1) fs pts ∧
      (∀ f ∈ fs, WellFormed f) ∧
      fs.length ≤ total - count ∧
      input = fs.flatten ++ rest ∧
      (decryptLoop A key fileID total maxFrame fuel count input).1 = pts.flatten ∧
      ((decryptLoop A key fileID total maxFrame fuel count input).2 = .ok () →
        count + fs.length = total ∧ rest = []) := by
  intro fuel
  induction fuel with
  | zero =>
    intro count input
    refine ⟨[], [], input, Chain.nil _, by simp, by simp, by simp, ?_, ?_⟩
    · cases input <;> simp [decryptLoop]
    · cases input with
      | nil => simp only [decryptLoop]; split <;> simp_all
      | cons _ _ => simp [decryptLoop]
  | succ f ih =>
    intro count input
    rcases input with _ | ⟨a, _ | ⟨b, _ | ⟨c, _ | ⟨d, rest⟩⟩⟩⟩
    · refine ⟨[], [], [], Chain.nil _, by simp, by simp, by simp, by simp [decryptLoop], ?_⟩
      simp only [decryptLoop]; split <;> simp_all
    · exact ⟨[], [], [a], Chain.nil _, by simp, by simp, by simp, by simp [decryptLoop],
        by simp [decryptLoop]⟩
    · exact ⟨[], [], [a, b], Chain.nil _, by simp, by simp, by simp, by simp [decryptLoop],
        by simp [decryptLoop]⟩
    · exact ⟨[], [], [a, b, c], Chain.nil _, by simp, by simp, by simp, by simp [decryptLoop],
        by simp [decryptLoop]⟩
    · rcases loop_step A key fileID total maxFrame f count a b c d rest with
        ⟨e, he⟩ | ⟨pt, hc, hpos, hl, h28, hopen, he⟩
      · exact ⟨[], [], a :: b :: c :: d :: rest, Chain.nil _, by simp, by simp,
          by simp, by rw [he]; rfl, by rw [he]; simp⟩
      · obtain ⟨fs, pts, rest', hch, hwf, hlen, hin, hout, hok⟩ :=
          ih (count + 1) (rest.drop (u32val a b c d))
        have hseal := A.open_some _ _ _ _ _ hopen
        have hbl : (rest.take (u32val a b c d)).length = u32val a b c d := by
          simp only [List.length_take]; omega
        have hframe : SealedFrame A key fileID (count + 1) total pt
            ([a, b, c, d] ++ rest.take (u32val a b c d)) := by
          refine ⟨(rest.take (u32val a b c d)).take 12, by simp only [List.length_take]; omega, ?_⟩
          rw [← hseal, List.take_append_drop]
          simp only [encodeFrame, hbl, u32be_u32val]
        have hwf1 : WellFormed ([a, b, c, d] ++ rest.take (u32val a b c d)) :=
          ⟨rest.take (u32val a b c d), by simp only [encodeFrame, hbl, u32be_u32val],
            by omega, by rw [hbl]; exact u32val_lt a b c d⟩
        refine ⟨([a, b, c, d] ++ rest.take (u32val a b c d)) :: fs, pt :: pts, rest',
          Chain.cons hframe hch, ?_, ?_, ?_, ?_, ?_⟩
        · intro g hg
          simp only [List.mem_cons] at hg
          rcases hg with rfl | hg
          · exact hwf1
          · exact hwf g hg
        · simp only [List.length_cons]; omega
        · simp only [List.flatten_cons, List.append_assoc, ← hin, List.take_append_drop]
          rfl
        · rw [he]; simp [hout]
        · rw [he]
          intro hk
          obtain ⟨h1, h2⟩ := hok hk
          exact ⟨by simp only [List.length_cons]; omega, h2⟩

/-- (10b) What streaming decryption can ever write, on *any* input: the plaintexts
of genuine, well-formed frames for chunks 1..j of this file, in order, read from a
prefix of the input. It may stop early (j < total) with an error after writing them.
On success, j = total and the whole input was consumed. -/
theorem stream_output_is_prefix (key fileID input : Bytes) (total maxFrame : Nat) :
    ∃ fs pts rest,
      Chain A key fileID total 1 fs pts ∧
      (∀ f ∈ fs, WellFormed f) ∧
      fs.length ≤ total ∧
      input = fs.flatten ++ rest ∧
      (decryptStream A key fileID total maxFrame input).1 = pts.flatten ∧
      ((decryptStream A key fileID total maxFrame input).2 = .ok () →
        fs.length = total ∧ rest = []) := by
  unfold decryptStream
  split
  · exact ⟨[], [], input, Chain.nil _, by simp, by simp, by simp, rfl, by simp⟩
  split
  · exact ⟨[], [], input, Chain.nil _, by simp, by simp, by simp, rfl, by simp⟩
  · obtain ⟨fs, pts, rest, hch, hwf, hlen, hin, hout, hok⟩ :=
      loop_prefix A key fileID total maxFrame input.length 0 input
    exact ⟨fs, pts, rest, hch, hwf, by omega, hin, hout, fun h => by
      obtain ⟨h1, h2⟩ := hok h; exact ⟨by omega, h2⟩⟩

/-- A key that is not 32 bytes writes nothing and fails (for a total in range;
a total out of range fails first, `decrypt_rejects_wrapping_total`). -/
theorem file_key_len_rejected (key fileID input : Bytes) (total maxFrame : Nat)
    (hk : key.length ≠ 32) (htotal : total < 2^32) :
    decryptStream A key fileID total maxFrame input = ([], .error .invalidKeyLength) := by
  simp [decryptStream, hk, Nat.not_le.mpr htotal]

/-- A total that would wrap in the AAD writes nothing and fails, before any
frame is read. -/
theorem decrypt_rejects_wrapping_total (key fileID input : Bytes) (total maxFrame : Nat)
    (htotal : 2^32 ≤ total) :
    decryptStream A key fileID total maxFrame input = ([], .error .positionOutOfRange) := by
  simp [decryptStream, htotal]

/-- Encryption refuses a position outside `1 ≤ idx ≤ total < 2^32`, whatever the key. -/
theorem encryptChunk_out_of_range (key nonce data : Bytes) (idx total : Nat) (fileID : Bytes)
    (h : ¬ InRange idx total) :
    encryptChunk A key nonce data idx total fileID = .error .positionOutOfRange := by
  simp [encryptChunk, chunkAAD, h]

/-- Every frame `EncryptChunk` produces is a genuine seal for an in-range
position. -/
theorem encryptChunk_ok (key nonce data : Bytes) (idx total : Nat) (fileID frame : Bytes)
    (hn : nonce.length = 12)
    (h : encryptChunk A key nonce data idx total fileID = .ok frame) :
    InRange idx total ∧ SealedFrame A key fileID idx total data frame := by
  unfold encryptChunk chunkAAD at h
  by_cases hr : InRange idx total
  · by_cases hk : key.length = 32
    · simp only [hr, hk, ite_true, ne_eq, not_true_eq_false, ite_false,
        Except.ok.injEq] at h
      exact ⟨hr, nonce, hn, h.symm⟩
    · simp [hr, hk] at h
  · simp [hr] at h

/-- (9) A zero length prefix is rejected before anything is written. -/
theorem parse_rejects_zero_length (key fileID rest : Bytes) (total maxFrame : Nat) :
    ∃ e, decryptStream A key fileID total maxFrame (u32be 0 ++ rest) = ([], .error e) := by
  unfold decryptStream
  split
  · exact ⟨_, rfl⟩
  split
  · exact ⟨_, rfl⟩
  simp only [u32be, List.cons_append, List.nil_append, List.length_cons, decryptLoop]
  split
  · exact ⟨_, rfl⟩
  next h => exact absurd (Or.inl (by decide)) h

/-- (9) A length prefix larger than the remaining bytes is rejected before anything is written. -/
theorem parse_rejects_overlong (key fileID body : Bytes) (total maxFrame n : Nat)
    (hn : n < 2^32) (hlong : body.length < n) :
    ∃ e, decryptStream A key fileID total maxFrame (u32be n ++ body) = ([], .error e) := by
  unfold decryptStream
  split
  · exact ⟨_, rfl⟩
  split
  · exact ⟨_, rfl⟩
  simp only [u32be, List.cons_append, List.nil_append, List.length_cons, decryptLoop,
    u32val_u32be hn]
  repeat' (first | exact ⟨_, rfl⟩ | omega | split)

/-- (9) A length prefix above `maxFrame` is rejected before anything is written. -/
theorem parse_rejects_oversize (key fileID body : Bytes) (total maxFrame n : Nat)
    (hn : n < 2^32) (hbig : maxFrame < n) :
    ∃ e, decryptStream A key fileID total maxFrame (u32be n ++ body) = ([], .error e) := by
  unfold decryptStream
  split
  · exact ⟨_, rfl⟩
  split
  · exact ⟨_, rfl⟩
  simp only [u32be, List.cons_append, List.nil_append, List.length_cons, decryptLoop,
    u32val_u32be hn]
  split
  · exact ⟨_, rfl⟩
  · omega

/-- The honest upload decrypts, from any starting chunk. -/
theorem loop_sealed (key fileID : Bytes) (total maxFrame : Nat) (hmax : maxFrame < 2^32) :
    ∀ (cs : List (Bytes × Bytes)) (count fuel : Nat),
      (∀ p ∈ cs, p.1.length = 12) →
      (∀ p ∈ cs, ∀ i, 12 + (A.Seal key p.1 p.2 (aad i total fileID)).length ≤ maxFrame) →
      count + cs.length = total →
      (sealFrames A key fileID total (count + 1) cs).flatten.length ≤ fuel →
      decryptLoop A key fileID total maxFrame fuel count
          (sealFrames A key fileID total (count + 1) cs).flatten =
        ((cs.map Prod.snd).flatten, .ok ())
  | [], count, fuel, _, _, htot, _ => by
    simp only [List.length_nil, Nat.add_zero] at htot
    simp [sealFrames, decryptLoop, htot]
  | (n, d) :: cs, count, fuel, hn, hfit, htot, hfuel => by
    have hn1 : n.length = 12 := hn (n, d) (by simp)
    have hf1 := hfit (n, d) (by simp) (count + 1)
    have htag := A.tag_len key n d (aad (count + 1) total fileID)
    have hopen := A.open_seal key n d (aad (count + 1) total fileID)
    have ih := fun f => loop_sealed key fileID total maxFrame hmax cs (count + 1) f
      (fun p hp => hn p (by simp [hp])) (fun p hp => hfit p (by simp [hp]))
      (by simp only [List.length_cons] at htot; omega)
    simp only [sealFrames, List.flatten_cons, encodeFrame] at hfuel ⊢
    generalize hs : A.Seal key n d (aad (count + 1) total fileID) = s at hf1 htag hopen hfuel ⊢
    generalize hR : (sealFrames A key fileID total (count + 1 + 1) cs).flatten = R at ih hfuel ⊢
    have hbt : (n ++ s).take 12 = n := List.take_left' hn1
    have hbd : (n ++ s).drop 12 = s := List.drop_left' hn1
    have hbl : (n ++ s).length = 12 + s.length := by simp [hn1]
    generalize n ++ s = body at hbt hbd hbl hfuel ⊢
    have hL : body.length < 2^32 := by omega
    simp only [u32be, List.length_append, List.length_cons, List.length_nil] at hfuel
    obtain ⟨f, rfl⟩ : ∃ f, fuel = f + 1 := ⟨fuel - 1, by omega⟩
    have c1 : ¬ (body.length = 0 ∨ maxFrame < body.length) := by omega
    have c2 : ¬ total < count + 1 := by simp only [List.length_cons] at htot; omega
    have c3 : ¬ (body ++ R).length < body.length := by simp
    have c4 : ¬ body.length < 28 := by omega
    have htk : (body ++ R).take body.length = body := List.take_left' rfl
    have hdr : (body ++ R).drop body.length = R := List.drop_left' rfl
    simp only [u32be, List.cons_append, List.nil_append, decryptLoop,
      u32val_u32be hL, c1, c2, c3, c4, htk, hdr, hbt, hbd, hopen, ite_false,
      ih f (by omega), List.map_cons, List.flatten_cons]

/-- (10) Round trip: the honest upload decrypts to the concatenated chunks. -/
theorem file_roundtrip (key fileID : Bytes) (cs : List (Bytes × Bytes)) (maxFrame : Nat)
    (hk : key.length = 32)
    (hn : ∀ p ∈ cs, p.1.length = 12)
    (hfit : ∀ p ∈ cs, ∀ i, 12 + (A.Seal key p.1 p.2 (aad i cs.length fileID)).length ≤ maxFrame)
    (hmax : maxFrame < 2^32) (hlen : cs.length < 2^32) :
    ∃ bytes, encryptFile A key fileID cs = .ok bytes ∧
      decryptStream A key fileID cs.length maxFrame bytes = ((cs.map Prod.snd).flatten, .ok ()) := by
  have hwrap : ¬ 2^32 ≤ cs.length := Nat.not_le.mpr hlen
  refine ⟨(sealFrames A key fileID cs.length 1 cs).flatten, by simp [encryptFile, hk, hwrap], ?_⟩
  have := loop_sealed A key fileID cs.length maxFrame hmax cs 0
    (sealFrames A key fileID cs.length 1 cs).flatten.length hn hfit (by simp) (Nat.le_refl _)
  simp only [decryptStream, hwrap, hk, ne_eq, not_true_eq_false, ite_false]
  exact this

/-- (11) Truncation, at any byte, of a genuine file is rejected. -/
theorem truncate_rejected (key fileID input tail : Bytes) (total maxFrame : Nat)
    (fs pts : List Bytes) (hfile : Chain A key fileID total 1 fs pts) (hlen : fs.length = total)
    (hwf : ∀ f ∈ fs, WellFormed f)
    (hcut : fs.flatten = input ++ tail) (htail : tail ≠ []) :
    ∃ e, (decryptStream A key fileID total maxFrame input).2 = .error e := by
  cases hres : (decryptStream A key fileID total maxFrame input).2 with
  | error e => exact ⟨e, rfl⟩
  | ok u =>
    obtain ⟨gs, _, rest, _, hgwf, _, hin, _, hok⟩ :=
      stream_output_is_prefix A key fileID input total maxFrame
    obtain ⟨hgl, rfl⟩ := hok hres
    rw [hin, List.append_nil] at hcut
    exact absurd (frames_prefix hwf hgwf (by omega) hcut).2 htail

/-- (11) Appending anything to a genuine file is rejected. -/
theorem extend_rejected (key fileID extra : Bytes) (total maxFrame : Nat)
    (fs pts : List Bytes) (hfile : Chain A key fileID total 1 fs pts) (hlen : fs.length = total)
    (hwf : ∀ f ∈ fs, WellFormed f) (hextra : extra ≠ []) :
    ∃ e, (decryptStream A key fileID total maxFrame (fs.flatten ++ extra)).2 = .error e := by
  cases hres : (decryptStream A key fileID total maxFrame (fs.flatten ++ extra)).2 with
  | error e => exact ⟨e, rfl⟩
  | ok u =>
    obtain ⟨gs, _, rest, _, hgwf, _, hin, _, hok⟩ :=
      stream_output_is_prefix A key fileID (fs.flatten ++ extra) total maxFrame
    obtain ⟨hgl, rfl⟩ := hok hres
    rw [List.append_nil] at hin
    exact absurd (frames_prefix hgwf hwf (by omega) hin.symm).2 hextra

/-- (11) Reordering: if any frame sits at a position other than the index it was
sealed for, the file is rejected. The frames may come from any number of genuine
uploads of this file (re-uploads of an index produce several genuine frames). -/
theorem reorder_rejected (key fileID : Bytes) (total maxFrame : Nat) (htotal : total < 2^32)
    (fs : List Bytes) (hwf : ∀ f ∈ fs, WellFormed f)
    (j : Nat) (hj : j < fs.length) (i : Nat) (pt : Bytes) (hi : i < 2^32)
    (hsealed : SealedFrame A key fileID i total pt fs[j]) (hmisplaced : i ≠ j + 1) :
    ∃ e, (decryptStream A key fileID total maxFrame fs.flatten).2 = .error e := by
  cases hres : (decryptStream A key fileID total maxFrame fs.flatten).2 with
  | error e => exact ⟨e, rfl⟩
  | ok u =>
    obtain ⟨gs, _, rest, hch, hgwf, _, hin, _, hok⟩ :=
      stream_output_is_prefix A key fileID fs.flatten total maxFrame
    obtain ⟨hgl, rfl⟩ := hok hres
    rw [List.append_nil] at hin
    have hfg := frames_roundtrip hwf hgwf hin
    subst hfg
    obtain ⟨pt', hpt'⟩ := chain_get A hch j hj
    have h1 : 1 + j < 2^32 := by omega
    have := aad_injective h1 htotal hi htotal (sealed_aad_eq A hpt' hsealed)
    omega

/-- (11) Reordering, for frames `EncryptChunk` actually produced: the precondition
it enforces discharges `reorder_rejected`'s `i < 2^32` and `total < 2^32`, so
position binding holds with no side condition on the position. -/
theorem reorder_rejected_encrypted (key fileID : Bytes) (total maxFrame : Nat)
    (fs : List Bytes) (hwf : ∀ f ∈ fs, WellFormed f)
    (j : Nat) (hj : j < fs.length) (i : Nat) (nonce pt : Bytes) (hn : nonce.length = 12)
    (henc : encryptChunk A key nonce pt i total fileID = .ok fs[j]) (hmisplaced : i ≠ j + 1) :
    ∃ e, (decryptStream A key fileID total maxFrame fs.flatten).2 = .error e := by
  obtain ⟨⟨-, hit, htotal⟩, hsealed⟩ := encryptChunk_ok A key nonce pt i total fileID fs[j] hn henc
  exact reorder_rejected A key fileID total maxFrame htotal fs hwf j hj i pt (by omega) hsealed
    hmisplaced

/-- (11) A frame sealed for another file ID, spliced in anywhere among well-formed
frames, is rejected — whatever index and total it was sealed for. -/
theorem splice_rejected (key fileID fileID' : Bytes) (total maxFrame idx' total' : Nat)
    (hdiff : fileID' ≠ fileID) (pre post : List Bytes) (x pt : Bytes)
    (hpre : ∀ f ∈ pre, WellFormed f) (hpost : ∀ f ∈ post, WellFormed f)
    (hx : SealedFrame A key fileID' idx' total' pt x) (hxw : WellFormed x) :
    ∃ e, (decryptStream A key fileID total maxFrame (pre ++ x :: post).flatten).2 = .error e := by
  have hwf : ∀ f ∈ pre ++ x :: post, WellFormed f := by
    intro f hf
    simp only [List.mem_append, List.mem_cons] at hf
    rcases hf with hf | rfl | hf
    · exact hpre f hf
    · exact hxw
    · exact hpost f hf
  cases hres : (decryptStream A key fileID total maxFrame (pre ++ x :: post).flatten).2 with
  | error e => exact ⟨e, rfl⟩
  | ok u =>
    obtain ⟨gs, _, rest, hch, hgwf, _, hin, _, hok⟩ :=
      stream_output_is_prefix A key fileID (pre ++ x :: post).flatten total maxFrame
    obtain ⟨_, rfl⟩ := hok hres
    rw [List.append_nil] at hin
    have hfg := frames_roundtrip hwf hgwf hin
    subst hfg
    have hj : pre.length < (pre ++ x :: post).length := by simp
    obtain ⟨pt', hpt'⟩ := chain_get A hch pre.length hj
    simp only [List.getElem_append_right (Nat.le_refl _), Nat.sub_self,
      List.getElem_cons_zero] at hpt'
    exact absurd (aad_fileID_injective (sealed_aad_eq A hx hpt')) hdiff

end PasswordExchange
