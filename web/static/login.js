"use strict";

const form = document.getElementById("login");
const errorBox = document.getElementById("error");

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  errorBox.hidden = true;
  const button = form.querySelector("button");
  button.disabled = true;
  try {
    const res = await fetch("/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password: form.password.value }),
    });
    if (res.ok) {
      location.href = "/";
      return;
    }
    const body = await res.json().catch(() => ({}));
    showError(body.error || "A belépés sikertelen.");
  } catch {
    showError("A bridge nem érhető el.");
  } finally {
    button.disabled = false;
  }
});

function showError(msg) {
  errorBox.textContent = msg;
  errorBox.hidden = false;
  form.password.select();
}
