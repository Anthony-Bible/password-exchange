import PasswordExchange.Bytes

/-!
# base64url (Go `base64.URLEncoding`)

Strings are modelled as their ASCII bytes. The encoder is padded
(`URLEncoding`, not `RawURLEncoding`). The decoder mirrors Go's non-strict
`DecodeString`, as observed empirically and pinned by the differential vectors:

* `\r` (13) and `\n` (10) are skipped anywhere;
* input length (after skipping) must be a multiple of 4;
* `=` padding is allowed only in the last quantum, as `xx==` or `xxx=`;
* unused low bits of the last sextet are ignored (not required to be zero).
-/
namespace PasswordExchange

/-- Sextet `v < 64` to its URL-safe alphabet character. -/
def b64char (v : Nat) : UInt8 :=
  if v < 26 then UInt8.ofNat (65 + v)
  else if v < 52 then UInt8.ofNat (71 + v)
  else if v < 62 then UInt8.ofNat (v - 4)
  else if v = 62 then 45
  else 95

def b64val (c : UInt8) : Option Nat :=
  let x := c.toNat
  if 65 ≤ x ∧ x < 91 then some (x - 65)
  else if 97 ≤ x ∧ x < 123 then some (x - 71)
  else if 48 ≤ x ∧ x < 58 then some (x + 4)
  else if x = 45 then some 62
  else if x = 95 then some 63
  else none

def pad : UInt8 := 61

def b64enc : Bytes → Bytes
  | [] => []
  | [a] =>
    [b64char (a.toNat / 4), b64char (a.toNat % 4 * 16), pad, pad]
  | [a, b] =>
    [b64char (a.toNat / 4), b64char (a.toNat % 4 * 16 + b.toNat / 16),
     b64char (b.toNat % 16 * 4), pad]
  | a :: b :: c :: rest =>
    [b64char (a.toNat / 4), b64char (a.toNat % 4 * 16 + b.toNat / 16),
     b64char (b.toNat % 16 * 4 + c.toNat / 64), b64char (c.toNat % 64)] ++ b64enc rest
termination_by structural b => b

/-- Decode one full quantum of four alphabet characters to three bytes. -/
def quantum3 (c0 c1 c2 c3 : UInt8) : Option Bytes := do
  let s0 ← b64val c0
  let s1 ← b64val c1
  let s2 ← b64val c2
  let s3 ← b64val c3
  pure [UInt8.ofNat (s0 * 4 + s1 / 16), UInt8.ofNat (s1 % 16 * 16 + s2 / 4),
        UInt8.ofNat (s2 % 4 * 64 + s3)]

/-- Decode the last quantum, which may carry padding. -/
def lastQuantum (c0 c1 c2 c3 : UInt8) : Option Bytes :=
  if c2 = pad ∧ c3 = pad then do
    let s0 ← b64val c0
    let s1 ← b64val c1
    pure [UInt8.ofNat (s0 * 4 + s1 / 16)]
  else if c3 = pad then do
    let s0 ← b64val c0
    let s1 ← b64val c1
    let s2 ← b64val c2
    pure [UInt8.ofNat (s0 * 4 + s1 / 16), UInt8.ofNat (s1 % 16 * 16 + s2 / 4)]
  else quantum3 c0 c1 c2 c3

def b64decCore : Bytes → Option Bytes
  | [] => some []
  | c0 :: c1 :: c2 :: c3 :: rest =>
    if rest.isEmpty then lastQuantum c0 c1 c2 c3
    else do
      let q ← quantum3 c0 c1 c2 c3
      let r ← b64decCore rest
      pure (q ++ r)
  | _ => none

def isNewline (c : UInt8) : Bool := c == 10 || c == 13

/-- Go `base64.URLEncoding.DecodeString`. -/
def b64dec (s : Bytes) : Option Bytes :=
  b64decCore (s.filter fun c => !isNewline c)

theorem b64val_char_fin : ∀ v : Fin 64, b64val (b64char v.val) = some v.val := by decide

theorem b64val_char {v : Nat} (h : v < 64) : b64val (b64char v) = some v :=
  b64val_char_fin ⟨v, h⟩

theorem b64char_ok_fin : ∀ v : Fin 64, b64char v.val ≠ pad ∧ isNewline (b64char v.val) = false := by
  decide

theorem b64char_ne_pad {v : Nat} (h : v < 64) : b64char v ≠ pad := (b64char_ok_fin ⟨v, h⟩).1
theorem b64char_nl {v : Nat} (h : v < 64) : isNewline (b64char v) = false := (b64char_ok_fin ⟨v, h⟩).2

theorem ofNat_eq {a : UInt8} {x : Nat} (h : x = a.toNat) : UInt8.ofNat x = a := by
  subst h; simp

theorem pad_nl : isNewline pad = false := rfl

theorem b64enc_no_nl (b : Bytes) : (b64enc b).filter (fun c => !isNewline c) = b64enc b := by
  induction b using b64enc.induct with
  | case1 => rfl
  | case2 a =>
    have := a.toNat_lt
    simp [b64enc, b64char_nl (show a.toNat / 4 < 64 by omega),
      b64char_nl (show a.toNat % 4 * 16 < 64 by omega), pad_nl]
  | case3 a b =>
    have := a.toNat_lt; have := b.toNat_lt
    simp [b64enc, b64char_nl (show a.toNat / 4 < 64 by omega),
      b64char_nl (show a.toNat % 4 * 16 + b.toNat / 16 < 64 by omega),
      b64char_nl (show b.toNat % 16 * 4 < 64 by omega), pad_nl]
  | case4 a b c rest ih =>
    have := a.toNat_lt; have := b.toNat_lt; have := c.toNat_lt
    simp [b64enc, b64char_nl (show a.toNat / 4 < 64 by omega),
      b64char_nl (show a.toNat % 4 * 16 + b.toNat / 16 < 64 by omega),
      b64char_nl (show b.toNat % 16 * 4 + c.toNat / 64 < 64 by omega),
      b64char_nl (show c.toNat % 64 < 64 by omega), ih]

theorem quantum3_enc (a b c : UInt8) :
    quantum3 (b64char (a.toNat / 4)) (b64char (a.toNat % 4 * 16 + b.toNat / 16))
      (b64char (b.toNat % 16 * 4 + c.toNat / 64)) (b64char (c.toNat % 64)) = some [a, b, c] := by
  have := a.toNat_lt; have := b.toNat_lt; have := c.toNat_lt
  simp only [quantum3, b64val_char (show a.toNat / 4 < 64 by omega),
    b64val_char (show a.toNat % 4 * 16 + b.toNat / 16 < 64 by omega),
    b64val_char (show b.toNat % 16 * 4 + c.toNat / 64 < 64 by omega),
    b64val_char (show c.toNat % 64 < 64 by omega)]
  simp only [Option.bind_eq_bind, Option.bind_some, Option.pure_def, Option.some.injEq,
    List.cons.injEq, and_true]
  refine ⟨ofNat_eq ?_, ofNat_eq ?_, ofNat_eq ?_⟩ <;> omega

theorem b64enc_ne_nil {b : Bytes} (h : b ≠ []) : b64enc b ≠ [] := by
  match b, h with
  | [_], _ => simp [b64enc]
  | [_, _], _ => simp [b64enc]
  | _ :: _ :: _ :: _, _ => simp [b64enc]

theorem b64decCore_enc (b : Bytes) : b64decCore (b64enc b) = some b := by
  induction b using b64enc.induct with
  | case1 => simp [b64enc, b64decCore]
  | case2 a =>
    have := a.toNat_lt
    simp only [b64enc, b64decCore, List.isEmpty_nil, lastQuantum, and_self, ite_true,
      b64val_char (show a.toNat / 4 < 64 by omega),
      b64val_char (show a.toNat % 4 * 16 < 64 by omega)]
    simp only [Option.bind_eq_bind, Option.bind_some, Option.pure_def, Option.some.injEq,
      List.cons.injEq, and_true]
    exact ofNat_eq (by omega)
  | case3 a b =>
    have := a.toNat_lt; have := b.toNat_lt
    have hne := b64char_ne_pad (show b.toNat % 16 * 4 < 64 by omega)
    simp only [b64enc, b64decCore, List.isEmpty_nil, lastQuantum, hne, false_and, ite_false, ite_true,
      b64val_char (show a.toNat / 4 < 64 by omega),
      b64val_char (show a.toNat % 4 * 16 + b.toNat / 16 < 64 by omega),
      b64val_char (show b.toNat % 16 * 4 < 64 by omega)]
    simp only [Option.bind_eq_bind, Option.bind_some, Option.pure_def, Option.some.injEq,
      List.cons.injEq, and_true]
    exact ⟨ofNat_eq (by omega), ofNat_eq (by omega)⟩
  | case4 a b c rest ih =>
    have := c.toNat_lt
    have hne := b64char_ne_pad (show c.toNat % 64 < 64 by omega)
    cases hr : rest with
    | nil =>
      simp only [b64enc, List.append_nil, b64decCore, List.isEmpty_nil, ite_true, lastQuantum, hne,
        and_false, ite_false]
      rw [quantum3_enc]
    | cons x xs =>
      have hne' : b64enc rest ≠ [] := b64enc_ne_nil (by simp [hr])
      rw [← hr]
      obtain ⟨y, ys, hy⟩ : ∃ y ys, b64enc rest = y :: ys := by
        cases h : b64enc rest with
        | nil => exact absurd h hne'
        | cons y ys => exact ⟨y, ys, rfl⟩
      simp only [b64enc, List.cons_append, List.nil_append, hy, b64decCore, List.isEmpty_cons]
      simp only [Bool.false_eq_true, ite_false, quantum3_enc, ← hy, ih]
      rfl

theorem b64_roundtrip (b : Bytes) : b64dec (b64enc b) = some b := by
  simp only [b64dec, b64enc_no_nl, b64decCore_enc]

/-- The decoder is not injective: several wire strings decode to the same bytes
(non-zero trailing bits, and skipped newlines). -/
theorem b64_malleable :
    b64dec [81, 81, 61, 61] = some [65] ∧      -- "QQ=="
    b64dec [81, 82, 61, 61] = some [65] ∧      -- "QR=="
    b64dec [81, 13, 81, 61, 61] = some [65] := by   -- "Q\rQ=="
  decide

end PasswordExchange
