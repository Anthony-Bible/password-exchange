import PasswordExchange.Bytes

/-!
# Ideal AEAD (symbolic)

The single security assumption of every theorem that mentions an `IdealAEAD`.
AES-256-GCM is *not* modelled; it is assumed to behave like this structure.

* `open_seal`   correctness: what was sealed opens.
* `open_some`   no forgeries: if opening succeeds, the ciphertext is exactly the
                seal of that plaintext under that key, nonce and AAD.
* `seal_inj`    no collisions: one (key, nonce) never seals two different
                (plaintext, AAD) pairs to the same bytes.
* `tag_len`     every seal carries at least the 16-byte tag.

Real AES-GCM meets `open_some`/`seal_inj` only up to a forgery or tag-collision
probability of about 2^-128 per attempt; that gap is argued on paper in the
README, not proved. Nonce length is not constrained here.

`toyAEAD` below is a concrete (and wildly insecure) instance, which proves the
structure is inhabited, so no theorem that assumes it is vacuous.
-/
namespace PasswordExchange

structure IdealAEAD where
  /-- `Seal key nonce plaintext aad` = ciphertext ‖ tag. -/
  Seal : Bytes → Bytes → Bytes → Bytes → Bytes
  /-- `Open key nonce ciphertext aad`. -/
  Open : Bytes → Bytes → Bytes → Bytes → Option Bytes
  open_seal : ∀ k n m a, Open k n (Seal k n m a) a = some m
  open_some : ∀ k n c a m, Open k n c a = some m → c = Seal k n m a
  seal_inj : ∀ k n m a m' a', Seal k n m a = Seal k n m' a' → m = m' ∧ a = a'
  tag_len : ∀ k n m a, 16 ≤ (Seal k n m a).length

/-! ## A concrete instance (non-vacuity witness) -/

/-- Self-delimiting escape code: each byte `b` becomes `1, b`; `0` terminates. -/
def esc : Bytes → Bytes
  | [] => [0]
  | b :: bs => 1 :: b :: esc bs

/-- Inverse of `esc`, returning the field and the remaining input. -/
def unesc : Bytes → Option (Bytes × Bytes)
  | [] => none
  | x :: rest =>
    if x = 0 then some ([], rest)
    else if x = 1 then
      match rest with
      | b :: rest' => (unesc rest').map fun p => (b :: p.1, p.2)
      | [] => none
    else none

theorem unesc_esc (f r : Bytes) : unesc (esc f ++ r) = some (f, r) := by
  induction f with
  | nil => simp only [esc, List.cons_append, List.nil_append]; rw [unesc.eq_def]; simp
  | cons b bs ih => simp only [esc, List.cons_append]; rw [unesc.eq_def]; simp [ih]

theorem unesc_esc' (f : Bytes) : unesc (esc f) = some (f, []) := by
  simpa using unesc_esc f []

def toySeal (k n m a : Bytes) : Bytes :=
  List.replicate 16 0 ++ esc k ++ esc n ++ esc m ++ esc a

def toyDecode (c : Bytes) : Option (Bytes × Bytes × Bytes × Bytes) := do
  let (k, r) ← unesc (c.drop 16)
  let (n, r) ← unesc r
  let (m, r) ← unesc r
  let (a, _) ← unesc r
  pure (k, n, m, a)

theorem toyDecode_seal (k n m a : Bytes) : toyDecode (toySeal k n m a) = some (k, n, m, a) := by
  simp [toyDecode, toySeal, List.append_assoc, unesc_esc, unesc_esc', List.drop_append]

def toyOpen (k n c a : Bytes) : Option Bytes :=
  match toyDecode c with
  | some (k', n', m, a') =>
    if c = toySeal k' n' m a' ∧ k' = k ∧ n' = n ∧ a' = a then some m else none
  | none => none

def toyAEAD : IdealAEAD where
  Seal := toySeal
  Open := toyOpen
  open_seal := by
    intro k n m a
    simp [toyOpen, toyDecode_seal]
  open_some := by
    intro k n c a m h
    unfold toyOpen at h
    split at h
    next =>
      split at h
      next hc => obtain ⟨hc, rfl, rfl, rfl⟩ := hc; cases h; exact hc
      next => cases h
    next => cases h
  seal_inj := by
    intro k n m a m' a' h
    have := congrArg toyDecode h
    simp only [toyDecode_seal, Option.some.injEq, Prod.mk.injEq] at this
    exact ⟨this.2.2.1, this.2.2.2⟩
  tag_len := by
    intro k n m a
    simp [toySeal]

end PasswordExchange
