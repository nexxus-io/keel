import { createRoot } from "react-dom/client";
import { StandardApp, type BusinessRoutes } from "@nexxus-io/keel-web/standard";
import { Button } from "@nexxus-io/keel-web/components/ui/button";
import { OrganizationPicker } from "@nexxus-io/keel-web/components/organization-picker";
import { useState } from "react";
import { session } from "@nexxus-io/keel-web/auth/session";
import "@nexxus-io/keel-web/styles.css";

function ExamplePage() {
  const [organization, setOrganization] = useState("");
  return <><Button className="mt-17" onClick={() => void session.initialize()}>示例业务页面</Button><OrganizationPicker id="demo-organization" value={organization} onChange={setOrganization} disabled={false} /></>;
}

const businessRoutes: BusinessRoutes = {
  "/demo/resources": ExamplePage,
};

createRoot(document.getElementById("root")!).render(
  <StandardApp businessRoutes={businessRoutes} />,
);
