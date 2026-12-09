import { createContext } from "react";
import logo from "../assets/keel.svg";

export interface BrandIdentity {
  name: string;
  logo: string;
  subtitle?: string;
}

export const BrandContext = createContext<BrandIdentity>({
  name: "Keel",
  logo,
  subtitle: "企业级应用底座",
});
