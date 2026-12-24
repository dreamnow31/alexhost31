using System.Net;
using System.Net.Http.Json;
using System.Text;
using System.Text.Json;

namespace Tarvis.Core;

public sealed record AccountSession(string Username, string AccessToken);
public sealed record AccountSummary(double? MaxClientMbps, string? PlanName, string? SubscriptionStatus, long? RemainingDays);

public interface IAccountSessionVault
{
    AccountSession? Load();
    void Save(AccountSession session);
    void Clear();
}

public sealed class AccountApiException(int statusCode, string message) : Exception(message)
{
    public int StatusCode { get; } = statusCode;
}

public sealed class AccountApiClient : IDisposable
{
    private const int MaxResponseBytes = 64 * 1024;
    private readonly HttpClient http;
    private readonly Uri baseUri;
    private readonly IAccountSessionVault sessions;

    public AccountApiClient(IAccountSessionVault sessions, string? baseUrl = null, HttpMessageHandler? handler = null)
    {
        this.sessions = sessions;
        string configured = (baseUrl ?? Environment.GetEnvironmentVariable("ALEXHOST31_ACCOUNT_API_URL") ?? "https://wdttplus.ru").Trim().TrimEnd('/');
        if (!Uri.TryCreate(configured + "/", UriKind.Absolute, out var uri) || uri.Scheme != Uri.UriSchemeHttps ||
            string.IsNullOrWhiteSpace(uri.Host) || uri.UserInfo.Length > 0 || uri.Query.Length > 0 || uri.Fragment.Length > 0)
            throw new ArgumentException("Account API must use a valid HTTPS URL.", nameof(baseUrl));
        baseUri = uri;
        http = new HttpClient(handler ?? new HttpClientHandler {
            AllowAutoRedirect = false,
            UseCookies = false,
            AutomaticDecompression = DecompressionMethods.None,
        }, disposeHandler: true) {
            Timeout = TimeSpan.FromSeconds(10),
            MaxResponseContentBufferSize = MaxResponseBytes,
        };
    }

    public async Task<AccountSummary> LoginAsync(string username, string password, CancellationToken token = default)
    {
        string cleanUsername = username.Trim();
        if (cleanUsername.Length is < 3 or > 64 || Encoding.UTF8.GetByteCount(password) is < 1 or > 72)
            throw new ArgumentException("Проверьте логин и пароль личного кабинета.");
        using var login = await SendJsonAsync(HttpMethod.Post, "/api/v1/auth/login",
            new { username = cleanUsername, password }, null, token);
        string accessToken = login.RootElement.TryGetProperty("access_token", out var value) ? value.GetString() ?? "" : "";
        if (accessToken.Length is < 1 or > 256) throw new AccountApiException(502, "Сервер вернул некорректную сессию.");
        var summary = await FetchSummaryAsync(accessToken, token);
        sessions.Save(new(cleanUsername, accessToken));
        return summary;
    }

    public async Task<AccountSummary?> RefreshAsync(CancellationToken token = default)
    {
        var session = sessions.Load();
        if (session == null) return null;
        try { return await FetchSummaryAsync(session.AccessToken, token); }
        catch (AccountApiException error) when (error.StatusCode == (int)HttpStatusCode.Unauthorized)
        {
            sessions.Clear();
            throw;
        }
    }

    public async Task LogoutAsync(CancellationToken token = default)
    {
        var session = sessions.Load();
        try
        {
            if (session != null)
            {
                using var response = await SendJsonAsync(HttpMethod.Post, "/api/v1/auth/logout", new { }, session.AccessToken, token);
            }
        }
        finally { sessions.Clear(); }
    }

    public AccountSession? CurrentSession() => sessions.Load();

    private async Task<AccountSummary> FetchSummaryAsync(string accessToken, CancellationToken token)
    {
        using var response = await SendJsonAsync(HttpMethod.Get, "/api/v1/account/summary", null, accessToken, token);
        var root = response.RootElement;
        double? speed = null;
        if (root.TryGetProperty("max_client_mbps", out var speedValue) && speedValue.ValueKind != System.Text.Json.JsonValueKind.Null)
        {
            if (speedValue.ValueKind != System.Text.Json.JsonValueKind.Number || !speedValue.TryGetDouble(out var parsed) ||
                !IsValidSpeedLimit(parsed))
                throw new AccountApiException(502, "Сервер вернул некорректное ограничение скорости.");
            speed = parsed;
        }
        long? days = null;
        if (root.TryGetProperty("remaining_days", out var daysValue) && daysValue.ValueKind == System.Text.Json.JsonValueKind.Number &&
            daysValue.TryGetInt64(out var parsedDays) && parsedDays >= 0) days = parsedDays;
        return new(speed,
            OptionalString(root, "plan_name"),
            OptionalString(root, "subscription_status"),
            days);
    }

    private async Task<JsonDocument> SendJsonAsync(HttpMethod method, string path, object? body, string? accessToken, CancellationToken token)
    {
        using var request = new HttpRequestMessage(method, new Uri(baseUri, path));
        request.Headers.Accept.ParseAdd("application/json");
        if (!string.IsNullOrEmpty(accessToken)) request.Headers.Authorization = new("Bearer", accessToken);
        if (body != null) request.Content = JsonContent.Create(body);
        using var response = await http.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, token);
        if (response.Content.Headers.ContentLength is > MaxResponseBytes)
            throw new AccountApiException(502, "Ответ личного кабинета слишком большой.");
        await using var stream = await response.Content.ReadAsStreamAsync(token);
        using var output = new MemoryStream();
        byte[] buffer = new byte[8192];
        try
        {
            int read;
            while ((read = await stream.ReadAsync(buffer, token)) > 0)
            {
                if (output.Length + read > MaxResponseBytes)
                    throw new AccountApiException(502, "Ответ личного кабинета слишком большой.");
                output.Write(buffer, 0, read);
            }
            if (!response.IsSuccessStatusCode)
            {
                string message = "Не удалось связаться с личным кабинетом.";
                try
                {
                    using var error = JsonDocument.Parse(output.ToArray());
                    if (error.RootElement.TryGetProperty("message", out var messageValue) && messageValue.ValueKind == System.Text.Json.JsonValueKind.String)
                        message = messageValue.GetString() ?? message;
                }
                catch (JsonException) { }
                throw new AccountApiException((int)response.StatusCode, message);
            }
            try { return output.Length == 0 ? JsonDocument.Parse("{}") : JsonDocument.Parse(output.ToArray()); }
            catch (JsonException) { throw new AccountApiException(502, "Личный кабинет вернул некорректный ответ."); }
        }
        finally { System.Security.Cryptography.CryptographicOperations.ZeroMemory(buffer); }
    }

    private static string? OptionalString(JsonElement root, string name) =>
        root.TryGetProperty(name, out var value) && value.ValueKind == System.Text.Json.JsonValueKind.String
            ? value.GetString() is { Length: > 0 } text ? text : null : null;

    private static bool IsValidSpeedLimit(double value)
    {
        if (!double.IsFinite(value) || value < 0 || value > 10_000 || (value > 0 && value < 0.1))
            return false;
        double scaled = value * 1000;
        return Math.Abs(scaled - Math.Round(scaled)) <= 1e-7;
    }

    public static string FormatSpeedLimit(double? mbps)
    {
        if (mbps is null || !double.IsFinite(mbps.Value) || mbps.Value < 0) return "Неизвестно";
        if (mbps.Value == 0) return "без ограничений";
        return mbps.Value.ToString("0.###", System.Globalization.CultureInfo.GetCultureInfo("ru-RU")) + " Мбит/с";
    }

    public void Dispose() => http.Dispose();
}
