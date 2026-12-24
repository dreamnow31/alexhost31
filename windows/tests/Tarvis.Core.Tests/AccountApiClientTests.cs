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
}
