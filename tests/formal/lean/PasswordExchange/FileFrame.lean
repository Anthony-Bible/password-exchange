import PasswordExchange.Bytes

/-!
# Frame layout

Model of the frame `EncryptChunk` writes (`file_encryption.go:85`):

    frame = u32be(uint32(len(sealed))) ‖ sealed        where sealed = nonce ‖ ct ‖ tag

A frame is *well formed* when its body is non-empty and its length fits the
u32 prefix; every frame `DecryptFileStream` accepts is well formed.
-/
namespace PasswordExchange

def encodeFrame (body : Bytes) : Bytes := u32be body.length ++ body

def WellFormed (frame : Bytes) : Prop :=
  ∃ body, frame = encodeFrame body ∧ 0 < body.length ∧ body.length < 2^32

theorem wf_ne_nil {f : Bytes} (hf : WellFormed f) : f ≠ [] := by
  obtain ⟨b, rfl, _, _⟩ := hf
  simp [encodeFrame, u32be]

/-- Two well-formed frames at the front of the same bytes are the same frame. -/
theorem wf_head {f g X Y : Bytes} (hf : WellFormed f) (hg : WellFormed g)
    (h : f ++ X = g ++ Y) : f = g ∧ X = Y := by
  obtain ⟨bf, rfl, _, hf1⟩ := hf
  obtain ⟨bg, rfl, _, hg1⟩ := hg
  simp only [encodeFrame, List.append_assoc] at h
  obtain ⟨hp, hr⟩ := List.append_inj h (by simp)
  have hl : bf.length = bg.length := u32be_injective hf1 hg1 hp
  obtain ⟨hb, hxy⟩ := List.append_inj hr hl
  subst hb
  exact ⟨rfl, hxy⟩

/-- (8) Concatenated well-formed frames decode uniquely: the length prefixes fix
the boundaries. Stated as injectivity of concatenation, because `parseFrames`
is dead code and `DecryptFileStream` reads frames one at a time (see FileScheme). -/
theorem frames_roundtrip {fs gs : List Bytes}
    (hf : ∀ f ∈ fs, WellFormed f) (hg : ∀ g ∈ gs, WellFormed g)
    (h : fs.flatten = gs.flatten) : fs = gs := by
  induction fs generalizing gs with
  | nil =>
    cases gs with
    | nil => rfl
    | cons g gs =>
      have := wf_ne_nil (hg g (by simp))
      simp at h; exact absurd h.1 this
  | cons f fs ih =>
    cases gs with
    | nil =>
      have := wf_ne_nil (hf f (by simp))
      simp at h; exact absurd h.1 this
    | cons g gs =>
      simp only [List.flatten_cons] at h
      obtain ⟨rfl, hr⟩ := wf_head (hf f (by simp)) (hg g (by simp)) h
      rw [ih (fun x hx => hf x (by simp [hx])) (fun x hx => hg x (by simp [hx])) hr]

/-- Equal-count prefix version: if `gs` and `fs` have the same number of frames
and one concatenation extends the other, they are equal and nothing is left over. -/
theorem frames_prefix {fs gs : List Bytes} {rest : Bytes}
    (hf : ∀ f ∈ fs, WellFormed f) (hg : ∀ g ∈ gs, WellFormed g)
    (hlen : fs.length = gs.length)
    (h : fs.flatten = gs.flatten ++ rest) : fs = gs ∧ rest = [] := by
  induction gs generalizing fs with
  | nil =>
    cases fs with
    | nil => simpa using h.symm
    | cons _ _ => simp at hlen
  | cons g gs ih =>
    cases fs with
    | nil => simp at hlen
    | cons f fs =>
      simp only [List.flatten_cons, List.append_assoc] at h
      obtain ⟨rfl, hr⟩ := wf_head (hf f (by simp)) (hg g (by simp)) h
      obtain ⟨rfl, rfl⟩ := ih (fun x hx => hf x (by simp [hx])) (fun x hx => hg x (by simp [hx]))
        (by simpa using hlen) hr
      exact ⟨rfl, rfl⟩

end PasswordExchange
