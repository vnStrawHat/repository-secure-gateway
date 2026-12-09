export type Theme = "dark" | "light";

const key = "rsg-theme";

export function getTheme(): Theme {
  return localStorage.getItem(key) === "light" ? "light" : "dark";
}

export function setTheme(t: Theme) {
  localStorage.setItem(key, t);
  document.documentElement.classList.toggle("dark", t === "dark");
}
