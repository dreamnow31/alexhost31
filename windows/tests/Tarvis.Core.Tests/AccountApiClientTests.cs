using System.Net;
using System.Text;
using Tarvis.App;

namespace Tarvis.Core.Tests;

public sealed class AccountApiClientTests
{
    [Fact]
    public async Task GetTariffsAsync_OrdersPendingPurchasesOldestFirst()
    {
        const string olderId = "11111111-1111-4111-8111-111111111111";
        const string newerId = "22222222-2222-4222-8222-222222222222";
        var handler = new StubHandler(_ => Json(HttpStatusCode.OK, $$"""
            {
              "subscriptions": [],
              "pending_activation": [
                { "id": "{{newerId}}", "plan_id": "p2", "plan_name": "Новый", "status": "pending_activation", "price_kopecks": 2000, "purchased_at": "2026-12-24T12:00:00Z" },
                { "id": "{{olderId}}", "plan_id": "p1", "plan_name": "Старый", "status": "pending_activation", "price_kopecks": 1000, "purchased_at": "2026-12-24T10:00:00Z" }
              ],
              "purchase_history": []
            }
            """));
        using var api = new AccountApiClient("https://account.test", handler);

        var result = await api.GetTariffsAsync("session-token");

        Assert.Equal(new[] { olderId, newerId }, result.PendingActivation.Select(item => item.Id));
    }

    [Fact]
    public async Task CancelPendingTariffPurchaseAsync_UsesAuthenticatedCancelEndpoint()
    {
        const string purchaseId = "11111111-1111-4111-8111-111111111111";
        HttpRequestMessage? captured = null;
        var handler = new StubHandler(request =>
        {
            captured = request;
            return Json(HttpStatusCode.OK, $$"""
                {
                  "id": "{{purchaseId}}",
                  "plan_id": "plan-1",
                  "plan_name": "Месячный",
                  "status": "cancelled",
                  "price_kopecks": 12500,
                  "purchased_at": "2026-12-24T10:00:00Z"
                }
                """);
        });
        using var api = new AccountApiClient("https://account.test", handler);

        var result = await api.CancelPendingTariffPurchaseAsync("session-token", purchaseId);

        Assert.Equal("cancelled", result.Status);
        Assert.Equal(12500, result.PriceKopecks);
        Assert.NotNull(captured);
        Assert.Equal(HttpMethod.Post, captured!.Method);
        Assert.Equal($"/api/v1/account/tariff-purchases/{purchaseId}/cancel", captured.RequestUri!.AbsolutePath);
        Assert.Equal("Bearer", captured.Headers.Authorization?.Scheme);
        Assert.Equal("session-token", captured.Headers.Authorization?.Parameter);
    }

    [Fact]
    public async Task CancelPendingTariffPurchaseAsync_ExposesConflictForAlreadyActivatedPurchase()
    {
        const string purchaseId = "11111111-1111-4111-8111-111111111111";
        var handler = new StubHandler(_ => Json(HttpStatusCode.Conflict,
            """{"message":"activated tariff purchase cannot be cancelled"}"""));
        using var api = new AccountApiClient("https://account.test", handler);

        var error = await Assert.ThrowsAsync<AccountApiException>(
            () => api.CancelPendingTariffPurchaseAsync("session-token", purchaseId));

        Assert.Equal(HttpStatusCode.Conflict, error.StatusCode);
    }

    private static HttpResponseMessage Json(HttpStatusCode status, string body) =>
        new(status) { Content = new StringContent(body, Encoding.UTF8, "application/json") };

    private sealed class StubHandler(Func<HttpRequestMessage, HttpResponseMessage> respond) : HttpMessageHandler
    {
        protected override Task<HttpResponseMessage> SendAsync(
            HttpRequestMessage request, CancellationToken cancellationToken) =>
            Task.FromResult(respond(request));
    }

    [Fact]
    public async Task GetBillingHistoryAsync_ParsesFinancialEventsAndUsesAuthenticatedEndpoint()
    {
        HttpRequestMessage? captured = null;
        var handler = new StubHandler(request =>
        {
            captured = request;
            return Json(HttpStatusCode.OK, """
                {
                  "items": [
                    {
                      "id": "ledger-1",
                      "kind": "top_up",
                      "status": "completed",
                      "amount_kopecks": 15000,
                      "currency": "RUB",
                      "description": "YooMoney top-up",
                      "reference_type": "payment",
                      "reference_id": "payment-1",
                      "provider": "",
                      "created_at": "2026-12-24T10:00:00Z"
                    },
                    {
                      "id": "payment-2",
                      "kind": "payment",
                      "status": "pending",
                      "amount_kopecks": 5000,
                      "currency": "RUB",
                      "description": "",
                      "reference_type": "payment",
                      "reference_id": "payment-2",
                      "provider": "yoomoney",
                      "created_at": "2026-12-24T11:00:00Z"
                    }
                  ]
                }
                """);
        });
        using var api = new AccountApiClient("https://account.test", handler);

        var result = await api.GetBillingHistoryAsync("session-token");

        Assert.Equal(2, result.Count);
        Assert.Equal("top_up", result[0].Kind);
        Assert.Equal(15000, result[0].AmountKopecks);
        Assert.Equal("pending", result[1].Status);
        Assert.Equal("yoomoney", result[1].Provider);
        Assert.NotNull(captured);
        Assert.Equal(HttpMethod.Get, captured!.Method);
        Assert.Equal("/api/v1/account/billing-history", captured.RequestUri!.AbsolutePath);
        Assert.Equal("Bearer", captured.Headers.Authorization?.Scheme);
        Assert.Equal("session-token", captured.Headers.Authorization?.Parameter);
    }

    [Theory]
    [InlineData("top_up", "Пополнение баланса")]
    [InlineData("subscription_charge", "Оплата подписки")]
    [InlineData("traffic_charge", "Оплата трафика")]
    [InlineData("unknown", "Операция баланса")]
    public void BillingKind_IsLocalized(string kind, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.BillingKind(kind));

    [Theory]
    [InlineData("completed", "Выполнено")]
    [InlineData("manual_review", "Проверяется")]
    [InlineData("refunded", "Возвращено")]
    [InlineData("unknown", "Статус уточняется")]
    public void BillingStatus_IsLocalized(string status, string expected) =>
        Assert.Equal(expected, AccountTariffPresentation.BillingStatus(status));

    [Fact]
    public async Task GetBillingHistoryAsync_SkipsMalformedItemsAndKeepsValidEntries()
    {
        var handler = new StubHandler(_ => Json(HttpStatusCode.OK, """
            {
              "items": [
                null,
                { "id": "missing-fields", "kind": "payment", "status": "completed" },
                { "id": "bad-date", "kind": "payment", "status": "completed", "created_at": "not-a-date" },
                { "id": "valid", "kind": "refund", "status": "completed", "created_at": "2026-12-24T12:00:00Z" }
              ]
            }
            """));
        using var api = new AccountApiClient("https://account.test", handler);

        var result = await api.GetBillingHistoryAsync("session-token");

        var item = Assert.Single(result);
        Assert.Equal("valid", item.Id);
        Assert.Equal("refund", item.Kind);
        Assert.Equal(0, item.AmountKopecks);
        Assert.Equal("RUB", item.Currency);
    }

    [Theory]
    [InlineData("null")]
    [InlineData("[]")]
    [InlineData("{\"items\":null}")]
    [InlineData("{\"items\":{}}")]
    public async Task GetBillingHistoryAsync_ReturnsEmptyForMalformedTopLevelPayload(string json)
    {
        var handler = new StubHandler(_ => Json(HttpStatusCode.OK, json));
        using var api = new AccountApiClient("https://account.test", handler);

        var result = await api.GetBillingHistoryAsync("session-token");

        Assert.Empty(result);
    }

    [Theory]
    [InlineData("session-a", "session-a", true)]
    [InlineData("session-a", "session-b", false)]
    [InlineData("session-a", null, false)]
    [InlineData("", "session-a", false)]
    public void IsCurrentSession_RejectsStaleOrMissingTokens(string? expected, string? current, bool expectedResult) =>
        Assert.Equal(expectedResult, AccountTariffPresentation.IsCurrentSession(expected, current));

}
