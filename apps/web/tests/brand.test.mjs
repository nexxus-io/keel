import assert from "node:assert/strict";
import { test } from "node:test";
import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

test("Keel brand defaults and custom brand render in compact and full layouts", async () => {
  const vite = await createServer({ server: { middlewareMode: true, ws: false }, appType: "custom", logLevel: "error" });
  try {
    const { Brand } = await vite.ssrLoadModule("/src/components/brand.tsx");
    const { BrandContext } = await vite.ssrLoadModule("/src/components/brand-context.ts");
    assert.match(renderToStaticMarkup(React.createElement(Brand)), /Keel/);
    const brand = { name: "星火跳动", logo: "/sparkdance.svg", subtitle: "XinghuoDance" };
    const render = (compact) => renderToStaticMarkup(React.createElement(BrandContext.Provider, { value: brand }, React.createElement(Brand, { compact })));
    assert.match(render(false), /星火跳动/);
    assert.match(render(false), /XinghuoDance/);
    assert.match(render(true), /sparkdance\.svg/);
    assert.doesNotMatch(render(true), /Keel|XinghuoDance/);
  } finally {
    await vite.close();
  }
});
