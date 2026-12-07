import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { StandardApp } from "@/editions/standard"
import "./index.css"

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <StandardApp />
  </StrictMode>,
)
