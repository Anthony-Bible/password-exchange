import PasswordExchange.AEAD
import PasswordExchange.Base64

/-!
# Message scheme

Model of `EncryptionService.Encrypt` / `Decrypt`
(`app/internal/domains/encryption/domain/service.go`) for one message, plus the
`base64.URLEncoding.DecodeString` that `message_service.go` applies to the result.

    wire = base64url(nonce ‖ Seal(key, nonce, plaintext, aad = nil))

The nonce is a parameter: the model says nothing about how random it is.
-/
namespace PasswordExchange

inductive MsgErr where
  | invalidKeyLength
  | base64DecodingFailed
  | invalidCiphertext
  | decryptionFailed
  deriving DecidableEq, Repr

variable (A : IdealAEAD)

/-- `Encrypt` for one plaintext with the given 12-byte nonce. -/
def msgEncrypt (key nonce m : Bytes) : Except MsgErr Bytes :=
  if key.length ≠ 32 then .error .invalidKeyLength
  else .ok (b64enc (nonce ++ A.Seal key nonce m []))

/-- `Decrypt` for one ciphertext. Returns base64url(plaintext), as Go does. -/
def msgDecrypt (key wire : Bytes) : Except MsgErr Bytes :=
  if key.length ≠ 32 then .error .invalidKeyLength
  else match b64dec wire with
    | none => .error .base64DecodingFailed
    | some ct =>
      if ct.length < 12 then .error .invalidCiphertext
      else match A.Open key (ct.take 12) (ct.drop 12) [] with
        | none => .error .decryptionFailed
        | some pt => .ok (b64enc pt)

/-- (1) Round trip through encrypt, decrypt and the caller's base64 decode. -/
theorem msg_roundtrip (key nonce m : Bytes) (hk : key.length = 32) (hn : nonce.length = 12) :
    ∃ w p, msgEncrypt A key nonce m = .ok w ∧ msgDecrypt A key w = .ok p ∧ b64dec p = some m := by
  refine ⟨b64enc (nonce ++ A.Seal key nonce m []), b64enc m, ?_, ?_, b64_roundtrip m⟩
  · simp [msgEncrypt, hk]
  · have hlen : ¬ (nonce ++ A.Seal key nonce m []).length < 12 := by simp [hn]
    simp only [msgDecrypt, hk, ne_eq, not_true_eq_false, ite_false, b64_roundtrip, hlen,
      List.take_left' hn, List.drop_left' hn, A.open_seal]

/-- (2) A key that is not 32 bytes is rejected by both directions. -/
theorem msg_key_len_rejected (key nonce m w : Bytes) (hk : key.length ≠ 32) :
    msgEncrypt A key nonce m = .error .invalidKeyLength ∧
    msgDecrypt A key w = .error .invalidKeyLength := by
  simp [msgEncrypt, msgDecrypt, hk]

/-- (3) A decoded ciphertext shorter than the nonce never yields a plaintext. -/
theorem msg_short_rejected (key w ct : Bytes) (hk : key.length = 32)
    (hd : b64dec w = some ct) (hs : ct.length < 12) :
    msgDecrypt A key w = .error .invalidCiphertext := by
  simp [msgDecrypt, hk, hd, hs]

/-- (4) Integrity: decryption succeeds only on (an encoding of) a genuine seal
of the returned plaintext under this key, with empty AAD. -/
theorem msg_only_genuine_accepted (key w p : Bytes) (h : msgDecrypt A key w = .ok p) :
    ∃ nonce m, nonce.length = 12 ∧ b64dec w = some (nonce ++ A.Seal key nonce m []) ∧
      b64dec p = some m := by
  unfold msgDecrypt at h
  split at h
  · cases h
  split at h
  · cases h
  next ct hct =>
    split at h
    · cases h
    next hlen =>
      split at h
      · cases h
      next pt hopen =>
        cases h
        have hseal := A.open_some _ _ _ _ _ hopen
        refine ⟨ct.take 12, pt, by simp; omega, ?_, b64_roundtrip pt⟩
        rw [hct, ← hseal, List.take_append_drop]

/-- (4') Contrapositive form: bytes that are not a seal under this key are rejected. -/
theorem msg_tamper_rejected (key w ct : Bytes) (hd : b64dec w = some ct)
    (hforged : ∀ nonce m, nonce.length = 12 → ct ≠ nonce ++ A.Seal key nonce m []) :
    ∃ e, msgDecrypt A key w = .error e := by
  cases hres : msgDecrypt A key w with
  | error e => exact ⟨e, rfl⟩
  | ok p =>
    obtain ⟨nonce, m, hn, hw, _⟩ := msg_only_genuine_accepted A key w p hres
    rw [hd] at hw
    exact absurd (Option.some.inj hw) (hforged nonce m hn)

end PasswordExchange
