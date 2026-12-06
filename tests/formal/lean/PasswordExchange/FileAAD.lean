import PasswordExchange.Bytes

/-!
# Chunk AAD

Model of `chunkAAD` (`file_encryption.go:244`):

    aad = u32be(uint32(chunkIndex)) ‖ u32be(uint32(totalChunks)) ‖ fileID
-/
namespace PasswordExchange

def aad (idx total : Nat) (fileID : Bytes) : Bytes :=
  u32be idx ++ u32be total ++ fileID

/-- The file ID is recovered from the AAD unconditionally (fixed-width prefix). -/
theorem aad_fileID_injective {i t i' t' : Nat} {f f' : Bytes}
    (h : aad i t f = aad i' t' f') : f = f' := by
  exact (List.append_inj h (by simp)).2

/-- The AAD encoding is unambiguous while index and total fit in a uint32. -/
theorem aad_injective {i t i' t' : Nat} {f f' : Bytes}
    (hi : i < 2^32) (ht : t < 2^32) (hi' : i' < 2^32) (ht' : t' < 2^32)
    (h : aad i t f = aad i' t' f') : i = i' ∧ t = t' ∧ f = f' := by
  obtain ⟨h12, h3⟩ := List.append_inj h (by simp)
  obtain ⟨h1, h2⟩ := List.append_inj h12 (by simp)
  exact ⟨u32be_injective hi hi' h1, u32be_injective ht ht' h2, h3⟩

/-- Without the bound it is not: Go's `uint32(...)` cast wraps. -/
theorem aad_wraps : aad 1 1 [] = aad (2^32 + 1) 1 [] := by
  decide

end PasswordExchange
