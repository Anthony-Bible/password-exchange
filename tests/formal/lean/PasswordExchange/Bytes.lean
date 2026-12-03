/-!
# Bytes and big-endian u32

Bytes are modelled as `List UInt8`. `u32be` mirrors `binary.BigEndian.PutUint32`
applied to `uint32(n)`: it keeps only `n mod 2^32`, exactly like the Go cast.
-/
namespace PasswordExchange

abbrev Bytes := List UInt8

/-- `binary.BigEndian.PutUint32(buf, uint32(n))`. -/
def u32be (n : Nat) : Bytes :=
  [UInt8.ofNat (n / 2^24), UInt8.ofNat (n / 2^16), UInt8.ofNat (n / 2^8), UInt8.ofNat n]

/-- `binary.BigEndian.Uint32` on four bytes. -/
def u32val (a b c d : UInt8) : Nat :=
  a.toNat * 2^24 + b.toNat * 2^16 + c.toNat * 2^8 + d.toNat

def u32beDec : Bytes → Option Nat
  | [a, b, c, d] => some (u32val a b c d)
  | _ => none

@[simp] theorem u32be_length (n : Nat) : (u32be n).length = 4 := rfl

theorem u32val_lt (a b c d : UInt8) : u32val a b c d < 2^32 := by
  have := a.toNat_lt; have := b.toNat_lt; have := c.toNat_lt; have := d.toNat_lt
  simp only [u32val]; omega

theorem u32be_roundtrip (n : Nat) (h : n < 2^32) : u32beDec (u32be n) = some n := by
  simp [u32be, u32beDec, u32val]
  omega

theorem u32be_injective {n m : Nat} (hn : n < 2^32) (hm : m < 2^32)
    (h : u32be n = u32be m) : n = m := by
  have h1 := u32be_roundtrip n hn
  rw [h, u32be_roundtrip m hm] at h1
  exact (Option.some.inj h1).symm

/-- Reading four bytes and writing them back gives the same four bytes. -/
theorem u32be_u32val (a b c d : UInt8) : u32be (u32val a b c d) = [a, b, c, d] := by
  have := a.toNat_lt; have := b.toNat_lt; have := c.toNat_lt; have := d.toNat_lt
  simp only [u32be, u32val, List.cons.injEq, and_true]
  refine ⟨?_, ?_, ?_, ?_⟩ <;> apply UInt8.toNat_inj.mp <;> simp <;> omega

/-- The four bytes of `u32be n` read back as `n`. -/
theorem u32val_u32be {n : Nat} (h : n < 2^32) :
    u32val (UInt8.ofNat (n / 2^24)) (UInt8.ofNat (n / 2^16)) (UInt8.ofNat (n / 2^8))
      (UInt8.ofNat n) = n := by
  have := u32be_roundtrip n h
  simpa [u32be, u32beDec] using this

end PasswordExchange
