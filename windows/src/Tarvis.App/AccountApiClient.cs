using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Text.Json;

namespace Tarvis.App;

internal sealed record AccountSummary(
    decimal? BalanceRub,
    string? SubscriptionStatus,
    long? RemainingDays,
    long? TrafficUsedBytes,
    long? TrafficQuotaBytes,
    long? PingMs,
    int? DeviceCount,
    string? PlanName);

internal sealed class AccountApiException(string message, HttpStatusCode? statusCode = null)
    : Exception(message)
{
    internal HttpStatusCode? StatusCode { get; } = statusCode;
}

/// <summary>
/// HTTP client for the shared AlexHost31 account API. It deliberately does not
/// invent defaults for missing account fields or persist credentials.
/// </summary>
internal sealed class AccountApiClient : IDisposable
{
    private readonly HttpClient http;

    internal AccountApiClient(string? baseUrl = null, HttpMessageHandler? handler = null)
    {
        string configured = (baseUrl ?? Environment.GetEnvironmentVariable("ALEXHOST31_API_BASE_URL") ?? "").Trim().TrimEnd('/');
        if (!Uri.TryCreate(configured, UriKind.Absolute, out var uri) ||
            uri.Scheme != Uri.UriSchemeHttps || !string.IsNullOrEmpty(uri.UserInfo) ||
            !string.IsNullOrEmpty(uri.Query) || !string.IsNullOrEmpty(uri.Fragment))
            throw new ArgumentException("Задайте HTTPS-адрес Account API через ALEXHOST31_API_BASE_URL.", nameof(baseUrl));

        http = handler is null ? new HttpClient() : new HttpClient(handler);
        http.BaseAddress = new Uri(uri.AbsoluteUri + "/");
        http.Timeout = TimeSpan.FromSeconds(15);
    }

    internal async Task<string> LoginAsync(string username, string password, CancellationToken cancellationToken = default)
    {
        if (string.IsNullOrWhiteSpace(username)) throw new AccountApiException("Введите логин.");
        if (string.IsNullOrEmpty(password)) throw new AccountApiException("Введите пароль.");

        using var response = await http.PostAsJsonAsync("api/v1/auth/login",
            new LoginRequest(username.Trim(), password), cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        string? token = ReadString(payload.RootElement, "access_token");
        return !string.IsNullOrWhiteSpace(token)
            ? token
            : throw new AccountApiException("Сервер не вернул токен доступа.", response.StatusCode);
    }

    internal async Task<AccountSummary> GetSummaryAsync(string accessToken, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Get, "api/v1/account/summary");
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        JsonElement root = payload.RootElement;
        return new AccountSummary(
            ReadDecimal(root, "balance_rub"),
            ReadString(root, "subscription_status"),
            ReadInt64(root, "remaining_days"),
            ReadInt64(root, "traffic_used_bytes"),
            ReadInt64(root, "traffic_quota_bytes"),
            ReadInt64(root, "ping_ms"),
            ReadInt32(root, "device_count"),
            ReadString(root, "plan_name"));
    }

    internal async Task LogoutAsync(string accessToken, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Post, "api/v1/auth/logout")
        {
            Content = JsonContent.Create(new { })
        };
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var _ = await ReadPayloadAsync(response, cancellationToken);
    }

    private static string RequireToken(string token) =>
        !string.IsNullOrWhiteSpace(token) ? token : throw new AccountApiException("Сессия не найдена. Войдите в аккаунт.");

    private static async Task<JsonDocument> ReadPayloadAsync(HttpResponseMessage response, CancellationToken cancellationToken)
    {
        string raw = await response.Content.ReadAsStringAsync(cancellationToken);
        JsonDocument? document = null;
        try { document = JsonDocument.Parse(raw); } catch (JsonException) { }

        if (!response.IsSuccessStatusCode)
        {
            string? serverMessage = document is null ? null : ReadString(document.RootElement, "message");
            document?.Dispose();
            string message = response.StatusCode switch
            {
                HttpStatusCode.Unauthorized => "Неверный логин и пароль либо сессия истекла.",
                HttpStatusCode.NotFound or HttpStatusCode.BadGateway or HttpStatusCode.ServiceUnavailable =>
                    "Сервис личного кабинета AlexHost31 пока недоступен.",
                _ => string.IsNullOrWhiteSpace(serverMessage)
                    ? $"Ошибка сервера ({(int)response.StatusCode})."
                    : serverMessage
            };
            throw new AccountApiException(message, response.StatusCode);
        }

        return document ?? throw new AccountApiException("Сервер вернул некорректный ответ.", response.StatusCode);
    }

    private static string? ReadString(JsonElement root, string name) =>
        root.ValueKind == JsonValueKind.Object && root.TryGetProperty(name, out var value) &&
        value.ValueKind == JsonValueKind.String ? value.GetString() : null;

    private static long? ReadInt64(JsonElement root, string name) =>
        root.ValueKind == JsonValueKind.Object && root.TryGetProperty(name, out var value) &&
        value.ValueKind == JsonValueKind.Number && value.TryGetInt64(out long number) ? number : null;

    private static int? ReadInt32(JsonElement root, string name) =>
        root.ValueKind == JsonValueKind.Object && root.TryGetProperty(name, out var value) &&
        value.ValueKind == JsonValueKind.Number && value.TryGetInt32(out int number) ? number : null;

    private static decimal? ReadDecimal(JsonElement root, string name) =>
        root.ValueKind == JsonValueKind.Object && root.TryGetProperty(name, out var value) &&
        value.ValueKind == JsonValueKind.Number && value.TryGetDecimal(out decimal number) ? number : null;

    public void Dispose() => http.Dispose();

    private sealed record LoginRequest(string Username, string Password);
}
