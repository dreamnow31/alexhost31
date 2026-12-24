using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.Json;
using Tarvis.Core;

namespace Tarvis.Core.Tests;

public sealed class AccountApiClientTests
{
    [Fact]
    public async Task LoginStoresOnlyTheBearerTokenAfterSummaryIsConfirmed()
    {
        var vault = new MemorySessionVault();
        var handler = new QueueHandler(
            request =>
            {
                Assert.Equal(HttpMethod.Post, request.Method);
                Assert.EndsWith("/api/v1/auth/login", request.RequestUri!.AbsolutePath);
                Assert.Contains("username", request.Content!.ReadAsStringAsync().GetAwaiter().GetResult());
                return Json(HttpStatusCode.OK, """{"access_token":"opaque-session-token","token_type":"Bearer"}""");
            },
            request =>
            {
                Assert.Equal(HttpMethod.Get, request.Method);
                Assert.Equal("Bearer", request.Headers.Authorization?.Scheme);
                Assert.Equal("opaque-session-token", request.Headers.Authorization?.Parameter);
                return Json(HttpStatusCode.OK, """{"max_client_mbps":0.1,"plan_name":"Base"}""");
            });
        using var api = new AccountApiClient(vault, "https://account.example.test", handler);

        var summary = await api.LoginAsync("test.user", "secret-password");

        Assert.Equal(0.1, summary.MaxClientMbps!.Value, 6);
        Assert.Equal("test.user", vault.Session?.Username);
        Assert.Equal("opaque-session-token", vault.Session?.AccessToken);
    }

    [Fact]
    public async Task RefreshClearsRevokedSessionAndDoesNotInventSpeed()
    {
        var vault = new MemorySessionVault { Session = new("test.user", "revoked-token") };
        var handler = new QueueHandler(_ => Json(HttpStatusCode.Unauthorized, """{"message":"session expired or revoked"}"""));
        using var api = new AccountApiClient(vault, "https://account.example.test", handler);

        await Assert.ThrowsAsync<AccountApiException>(() => api.RefreshAsync());

        Assert.Null(vault.Session);
    }

    [Fact]
    public async Task RefreshReturnsNullForAnUnconfiguredSpeedLimit()
    {
        var vault = new MemorySessionVault { Session = new("test.user", "valid-token") };
        var handler = new QueueHandler(_ => Json(HttpStatusCode.OK, """{"plan_name":"Base"}"""));
        using var api = new AccountApiClient(vault, "https://account.example.test", handler);

        var summary = await api.RefreshAsync();

        Assert.NotNull(summary);
        Assert.Null(summary!.MaxClientMbps);
    }

    [Theory]
    [InlineData(0.001)]
    [InlineData(0.099)]
    [InlineData(0.1001)]
    [InlineData(10000.001)]
    [InlineData(10001)]
    public async Task RefreshRejectsSpeedValuesOutsideTheAccountContract(double speed)
    {
        var vault = new MemorySessionVault { Session = new("test.user", "valid-token") };
        var json = JsonSerializer.Serialize(new { max_client_mbps = speed });
        var handler = new QueueHandler(_ => Json(HttpStatusCode.OK, json));
        using var api = new AccountApiClient(vault, "https://account.example.test", handler);

        await Assert.ThrowsAsync<AccountApiException>(() => api.RefreshAsync());
    }

    [Fact]
    public async Task LogoutClearsLocalSessionWhenServerReturnsNoContent()
    {
        var vault = new MemorySessionVault { Session = new("test.user", "valid-token") };
        var handler = new QueueHandler(request =>
        {
            Assert.Equal(HttpMethod.Post, request.Method);
            Assert.Equal("Bearer", request.Headers.Authorization?.Scheme);
            return new HttpResponseMessage(HttpStatusCode.NoContent);
        });
        using var api = new AccountApiClient(vault, "https://account.example.test", handler);

        await api.LogoutAsync();

        Assert.Null(vault.Session);
    }

    [Theory]
    [InlineData(0.1, "0,1 Мбит/с")]
    [InlineData(100.5, "100,5 Мбит/с")]
    [InlineData(0.0, "без ограничений")]
    [InlineData(null, "Неизвестно")]
    public void SpeedLimitFormattingIsExplicit(double? value, string expected) =>
        Assert.Equal(expected, AccountApiClient.FormatSpeedLimit(value));

    [Fact]
    public void ApiRejectsNonHttpsBaseUrls()
    {
        Assert.Throws<ArgumentException>(() => new AccountApiClient(new MemorySessionVault(), "http://account.example.test"));
    }

    private static HttpResponseMessage Json(HttpStatusCode status, string body) => new(status)
    {
        Content = new StringContent(body, Encoding.UTF8, "application/json"),
    };

    private sealed class MemorySessionVault : IAccountSessionVault
    {
        public AccountSession? Session { get; set; }
        public AccountSession? Load() => Session;
        public void Save(AccountSession session) => Session = session;
        public void Clear() => Session = null;
    }

    private sealed class QueueHandler(params Func<HttpRequestMessage, HttpResponseMessage>[] replies) : HttpMessageHandler
    {
        private readonly Queue<Func<HttpRequestMessage, HttpResponseMessage>> queue = new(replies);
        protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request, CancellationToken cancellationToken)
        {
            if (queue.Count == 0) throw new InvalidOperationException("Unexpected account API request.");
            return Task.FromResult(queue.Dequeue()(request));
        }
    }
}
