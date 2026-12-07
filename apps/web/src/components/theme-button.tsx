import { useEffect, useState } from "react";
import { Moon, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";

export function ThemeButton() {
  const [dark, setDark] = useState(() => {
    try {
      const saved = localStorage.getItem("keel-theme");
      if (saved === "dark" || saved === "light") return saved === "dark";
    } catch {
      /* use system preference */
    }
    return matchMedia("(prefers-color-scheme: dark)").matches;
  });
  useEffect(() => {
    document.documentElement.classList.toggle("dark", dark);
    try {
      localStorage.setItem("keel-theme", dark ? "dark" : "light");
    } catch {
      /* preference remains in memory */
    }
  }, [dark]);
  return (
    <Button
      variant="ghost"
      size="icon"
      aria-label={dark ? "切换浅色主题" : "切换深色主题"}
      onClick={() => setDark(!dark)}
    >
      {dark ? <Sun /> : <Moon />}
    </Button>
  );
}
