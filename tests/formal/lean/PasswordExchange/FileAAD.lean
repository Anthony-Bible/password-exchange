import PasswordExchange.Bytes

/-!
# Chunk AAD

Model of `encodeChunkAAD` and `chunkAAD` (`file_encryption.go`).

`aad` is the raw encoding, `encodeChunkAAD`, which wraps like Go's `uint32(...)`:

    aad = u32be(uint32(chunkIndex)) ‖ u32be(uint32(totalChunks)) ‖ fileID

`chunkAAD` is the checked encoder every caller uses: it returns `none` (Go: an
`ErrChunkPositionOutOfRange` error) unless `InRange idx total`. `aad_wraps` is
the reason for the upper bound. Go's negative ints are not modelled (`Nat`); Go
rejects them through the same `1 ≤ idx` and `idx ≤ total` comparisons.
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

/-- The precondition `chunkAAD` enforces: `1 ≤ idx ≤ total ≤ 2^32 - 1`. -/
def InRange (idx total : Nat) : Prop := 1 ≤ idx ∧ idx ≤ total ∧ total < 2^32

instance (idx total : Nat) : Decidable (InRange idx total) := by
  unfold InRange; infer_instance

/-- `chunkAAD`: the raw encoding, only for positions in range. -/
def chunkAAD (idx total : Nat) (fileID : Bytes) : Option Bytes :=
  if InRange idx total then some (aad idx total fileID) else none

/-- With the precondition, the AAD determines the position and file outright:
no side conditions, unlike `aad_injective`. -/
theorem chunkAAD_injective {i t i' t' : Nat} {f f' x : Bytes}
    (h : chunkAAD i t f = some x) (h' : chunkAAD i' t' f' = some x) :
    i = i' ∧ t = t' ∧ f = f' := by
  unfold chunkAAD at h h'
  split at h <;> split at h' <;> simp_all only [Option.some.injEq, reduceCtorEq]
  next hr hr' =>
    obtain ⟨-, hit, ht⟩ := hr
    obtain ⟨-, hit', ht'⟩ := hr'
    exact aad_injective (by omega) ht (by omega) ht' (h.trans h'.symm)

/-- The position `aad_wraps` collides is refused. -/
theorem chunkAAD_rejects_wrap : chunkAAD (2^32 + 1) (2^32 + 1) [] = none := by
  simp [chunkAAD, InRange]

end PasswordExchange
