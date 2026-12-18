const SOURCE = {
  owner: "admin",
  name: "provider_e2e_dup_src",
  displayName: "E2E Duplicate Source",
  category: "OAuth",
  type: "GitHub",
  method: "Normal",
  clientId: "e2e-client-id",
  clientSecret: "e2e-client-secret",
  host: "github.com",
  providerUrl: "https://github.com",
};

/** Removes providers this spec created, including a copy left behind by a failed run. */
function deleteE2eProviders() {
  cy.request({
    method: "GET",
    url: "/api/get-global-providers",
    qs: {p: 1, pageSize: 100, field: "name", value: "provider_e2e_dup"},
  }).then((res) => {
    const rows = (res.body.data || []).filter((provider) => String(provider.name).startsWith("provider_e2e_dup"));
    cy.wrap(rows).each((provider) => {
      cy.request("POST", "/api/delete-provider", {owner: provider.owner, name: provider.name})
        .its("body.status")
        .should("eq", "ok");
    });
  });
}

describe("Test providers", () => {
  beforeEach(() => {
    cy.openConsole();
    deleteE2eProviders();
  });

  afterEach(() => {
    deleteE2eProviders();
  });

  it("test providers", () => {
    cy.visitListPage("/providers");
    cy.openFirstRow();
  });

  it("duplicates a provider and opens the copy for editing", () => {
    cy.request("POST", "/api/add-provider", {...SOURCE, createdTime: new Date().toISOString()})
      .its("body.status")
      .should("eq", "ok");

    cy.visitListPage("/providers");
    cy.contains("tbody tr", SOURCE.name).contains("button", "Duplicate").click();

    cy.location("pathname", {timeout: 20000}).should("match", /^\/providers\/admin\/provider_e2e_dup_src_.+/);
    cy.get("h1").should("contain", "Edit Provider");
    cy.get("[data-label-key='general:Name'] input").invoke("val").should("match", /^provider_e2e_dup_src_.+/);
    cy.get("[data-label-key='general:Display name'] input").invoke("val").should("match", /^Copy Provider - provider_e2e_dup_src_/);
    cy.contains("label", "Client ID").parent().find("input").should("have.value", SOURCE.clientId);
    // the edit page masks the secret; the real value is checked through the API below
    cy.contains("label", "Client secret").parent().find("input").should("have.value", "***");

    cy.location("pathname").then((pathname) => {
      const name = decodeURIComponent(pathname.split("/").pop());
      cy.request({
        method: "GET",
        url: "/api/get-provider",
        qs: {id: `admin/${name}`, withSecret: "1"},
      }).then((res) => {
        expect(res.body.status).to.eq("ok");
        expect(res.body.data.name).to.eq(name);
        expect(res.body.data.owner).to.eq(SOURCE.owner);
        expect(res.body.data.category).to.eq(SOURCE.category);
        expect(res.body.data.type).to.eq(SOURCE.type);
        expect(res.body.data.clientId).to.eq(SOURCE.clientId);
        expect(res.body.data.clientSecret).to.eq(SOURCE.clientSecret);
        expect(res.body.data.host).to.eq(SOURCE.host);
        expect(res.body.data.providerUrl).to.eq(SOURCE.providerUrl);
      });

      cy.request({
        method: "GET",
        url: "/api/get-provider",
        qs: {id: `${SOURCE.owner}/${SOURCE.name}`, withSecret: "1"},
      }).its("body.data.clientSecret").should("eq", SOURCE.clientSecret);
    });
  });
});
