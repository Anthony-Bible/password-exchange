import PasswordExchange.MessageScheme
import PasswordExchange.FileScheme

/-!
# Non-vacuity

The headline theorems assume an `IdealAEAD` and side conditions such as
"each seal fits in a frame". These examples discharge every hypothesis for the
concrete `toyAEAD`, so the assumptions are jointly satisfiable and the theorems
say something.
-/
namespace PasswordExchange

def toyKey : Bytes := List.replicate 32 7
def toyNonce : Bytes := List.replicate 12 3
def toyFileID : Bytes := [99, 51, 52]   -- "c34"

theorem esc_length (b : Bytes) : (esc b).length = 2 * b.length + 1 := by
  induction b with
  | nil => rfl
  | cons _ _ ih => simp [esc, ih]; omega

/-- Two chunks, sealed and decrypted end to end with the toy AEAD. -/
theorem toy_file_roundtrip :
    ∃ bytes, encryptFile toyAEAD toyKey toyFileID [(toyNonce, [1, 2]), (toyNonce, [3])] = .ok bytes ∧
      decryptStream toyAEAD toyKey toyFileID 2 4096 bytes = ([1, 2, 3], .ok ()) := by
  have := file_roundtrip toyAEAD toyKey toyFileID [(toyNonce, [1, 2]), (toyNonce, [3])] 4096
    (by decide)
    (by intro p hp; simp at hp; rcases hp with rfl | rfl <;> rfl)
    (by
      intro p hp i
      simp at hp
      rcases hp with rfl | rfl <;>
        simp [toyAEAD, toySeal, esc_length, aad, toyKey, toyNonce, toyFileID])
    (by decide)
    (by simp)
  simpa using this

/-- The precondition is not vacuous either: chunk 1 of 2 encrypts, and the
position `aad_wraps` collides with chunk 1 is refused. -/
theorem toy_encryptChunk_range :
    (∃ f, encryptChunk toyAEAD toyKey toyNonce [1] 1 2 toyFileID = .ok f) ∧
    encryptChunk toyAEAD toyKey toyNonce [1] (2^32 + 1) (2^32 + 1) toyFileID =
      .error .positionOutOfRange := by
  refine ⟨⟨encodeFrame (toyNonce ++ toyAEAD.Seal toyKey toyNonce [1] (aad 1 2 toyFileID)), ?_⟩,
    encryptChunk_out_of_range _ _ _ _ _ _ _ (by simp [InRange])⟩
  simp [encryptChunk, chunkAAD, InRange, toyKey]

theorem toy_msg_roundtrip :
    ∃ w p, msgEncrypt toyAEAD toyKey toyNonce [104, 105] = .ok w ∧
      msgDecrypt toyAEAD toyKey w = .ok p ∧ b64dec p = some [104, 105] :=
  msg_roundtrip toyAEAD toyKey toyNonce [104, 105] rfl rfl

end PasswordExchange
