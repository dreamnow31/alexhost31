using System.Net;
using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Text.Json;

namespace Tarvis.App;

internal sealed record AccountSubscription(
    string Id,
    string PlanId,
    string PlanName,
    string Status,
    DateTimeOffset StartsAt,
    DateTimeOffset? EndsAt,
    bool AutoRenew,
    long PriceKopecks);

internal sealed record TariffPurchase(
    string Id,
    string PlanId,
    string PlanName,
    string Status,
    long PriceKopecks,
    DateTimeOffset PurchasedAt,
    DateTimeOffset? ActivatedAt,
    string? SubscriptionId);

internal sealed record AccountTariffs(
    IReadOnlyList<AccountSubscription> Subscriptions,
    IReadOnlyList<TariffPurchase> PendingActivation,
    IReadOnlyList<TariffPurchase> PurchaseHistory);

internal sealed record AccountPlan(
    string Id, string Name, string Category, string BillingInterval, long MonthlyPriceKopecks,
    bool PriceOnRequest, int IncludedDevices, int MaxDevices, long ExtraDeviceMonthlyKopecks,
    int MaxMembers, int Version);

internal sealed record BillingHistoryItem(
    string Id, string Kind, string Status, long AmountKopecks, string Currency,
    string Description, string ReferenceType, string ReferenceId, string Provider,
    DateTimeOffset CreatedAt);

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
        http.BaseAddress = new Uri(uri.AbsoluteUri.TrimEnd('/') + "/");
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

    internal async Task<IReadOnlyList<AccountPlan>> GetCatalogAsync(CancellationToken cancellationToken = default)
    {
        using var response = await http.GetAsync("api/v1/plans", cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        JsonElement root = payload.RootElement;
        var result = new List<AccountPlan>();
        if (!root.TryGetProperty("plans", out var plans) || plans.ValueKind != JsonValueKind.Array)
            return result;
        foreach (JsonElement plan in plans.EnumerateArray())
        {
            if (ReadString(plan, "id") is not { } id || ReadString(plan, "name") is not { } name)
                continue;
            result.Add(new AccountPlan(id, name, ReadString(plan, "category") ?? "personal",
                ReadString(plan, "billing_interval") ?? "month", ReadInt64(plan, "monthly_price_kopecks") ?? 0,
                ReadBoolean(plan, "price_on_request") ?? false, ReadInt32(plan, "included_devices") ?? 0,
                ReadInt32(plan, "max_devices") ?? 0, ReadInt64(plan, "extra_device_monthly_kopecks") ?? 0,
                ReadInt32(plan, "max_members") ?? 1, ReadInt32(plan, "version") ?? 1));
        }
        return result;
    }

    internal async Task<AccountTariffs> GetTariffsAsync(string accessToken, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Get, "api/v1/account/subscriptions");
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        JsonElement root = payload.RootElement;
        var subscriptions = new List<AccountSubscription>();
        if (root.TryGetProperty("subscriptions", out var items) && items.ValueKind == JsonValueKind.Array)
        {
            foreach (JsonElement item in items.EnumerateArray())
            {
                if (ReadString(item, "id") is not { } id ||
                    ReadString(item, "plan_id") is not { } planId ||
                    ReadString(item, "status") is not { } status ||
                    !ReadDateTimeOffset(item, "starts_at").HasValue)
                    continue;
                subscriptions.Add(new AccountSubscription(id, planId,
                    ReadString(item, "plan_name") ?? "—", status,
                    ReadDateTimeOffset(item, "starts_at")!.Value,
                    ReadDateTimeOffset(item, "ends_at"),
                    ReadBoolean(item, "auto_renew") ?? false,
                    ReadInt64(item, "price_kopecks") ?? 0));
            }
        }

        var pending = new List<TariffPurchase>();
        if (root.TryGetProperty("pending_activation", out var queued) && queued.ValueKind == JsonValueKind.Array)
        {
            foreach (JsonElement item in queued.EnumerateArray())
                if (TryReadTariffPurchase(item) is { } purchase) pending.Add(purchase);
        }
        var history = new List<TariffPurchase>();
        if (root.TryGetProperty("purchase_history", out var purchases) && purchases.ValueKind == JsonValueKind.Array)
        {
            foreach (JsonElement item in purchases.EnumerateArray())
                if (TryReadTariffPurchase(item) is { } purchase) history.Add(purchase);
        }
        // The API history is newest-first; prepaid activation must be oldest-first.
        pending = pending
            .OrderBy(purchase => purchase.PurchasedAt)
            .ThenBy(purchase => purchase.Id, StringComparer.Ordinal)
            .ToList();

        return new AccountTariffs(subscriptions, pending, history);
    }

    internal async Task<IReadOnlyList<BillingHistoryItem>> GetBillingHistoryAsync(
        string accessToken, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Get, "api/v1/account/billing-history");
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        var result = new List<BillingHistoryItem>();
        if (payload.RootElement.ValueKind != JsonValueKind.Object ||
            !payload.RootElement.TryGetProperty("items", out var items) ||
            items.ValueKind != JsonValueKind.Array)
            return result;

        foreach (JsonElement item in items.EnumerateArray())
        {
            DateTimeOffset? createdAt = ReadDateTimeOffset(item, "created_at");
            if (ReadString(item, "id") is not { } id ||
                ReadString(item, "kind") is not { } kind ||
                ReadString(item, "status") is not { } status ||
                createdAt is null)
                continue;
            result.Add(new BillingHistoryItem(id, kind, status,
                ReadInt64(item, "amount_kopecks") ?? 0,
                ReadString(item, "currency") ?? "RUB",
                ReadString(item, "description") ?? "",
                ReadString(item, "reference_type") ?? "",
                ReadString(item, "reference_id") ?? "",
                ReadString(item, "provider") ?? "",
                createdAt.Value));
        }
        return result;
    }

    internal async Task SetSubscriptionAutoRenewAsync(
        string accessToken, string subscriptionId, bool enabled, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(new HttpMethod("PATCH"),
            $"api/v1/account/subscriptions/{Uri.EscapeDataString(RequireIdentifier(subscriptionId))}/auto-renew")
        {
            Content = JsonContent.Create(new { enabled })
        };
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var _ = await ReadPayloadAsync(response, cancellationToken);
    }

    internal async Task<TariffPurchase> PurchaseTariffAsync(
        string accessToken, string planId, string idempotencyKey, bool activateNow,
        CancellationToken cancellationToken = default)
    {
        if (string.IsNullOrWhiteSpace(planId)) throw new AccountApiException("Не выбран тариф.");
        if (string.IsNullOrWhiteSpace(idempotencyKey)) throw new AccountApiException("Не задан ключ операции покупки.");
        using var request = new HttpRequestMessage(HttpMethod.Post, "api/v1/account/tariff-purchases")
        {
            Content = JsonContent.Create(new { plan_id = planId, idempotency_key = idempotencyKey, activate_now = activateNow })
        };
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        return TryReadTariffPurchase(payload.RootElement)
            ?? throw new AccountApiException("Сервер вернул неполные данные покупки.", response.StatusCode);
    }

    internal async Task<TariffPurchase> ActivateTariffPurchaseAsync(
        string accessToken, string purchaseId, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Post,
            $"api/v1/account/tariff-purchases/{Uri.EscapeDataString(RequireIdentifier(purchaseId))}/activate")
        {
            Content = JsonContent.Create(new { })
        };
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        return TryReadTariffPurchase(payload.RootElement)
            ?? throw new AccountApiException("Сервер вернул неполные данные активации.", response.StatusCode);
    }

    internal async Task<TariffPurchase> CancelPendingTariffPurchaseAsync(
        string accessToken, string purchaseId, CancellationToken cancellationToken = default)
    {
        using var request = new HttpRequestMessage(HttpMethod.Post,
            $"api/v1/account/tariff-purchases/{Uri.EscapeDataString(RequireIdentifier(purchaseId))}/cancel")
        {
            Content = JsonContent.Create(new { })
        };
        request.Headers.Authorization = new AuthenticationHeaderValue("Bearer", RequireToken(accessToken));
        using var response = await http.SendAsync(request, cancellationToken);
        using var payload = await ReadPayloadAsync(response, cancellationToken);
        return TryReadTariffPurchase(payload.RootElement)
            ?? throw new AccountApiException("Сервер вернул неполные данные отмены покупки.", response.StatusCode);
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

    private static string RequireIdentifier(string value) =>
        Guid.TryParse(value, out _) ? value : throw new AccountApiException("Некорректный идентификатор операции.");

    private static bool? ReadBoolean(JsonElement root, string name) =>
        root.ValueKind == JsonValueKind.Object && root.TryGetProperty(name, out var value) &&
        (value.ValueKind == JsonValueKind.True || value.ValueKind == JsonValueKind.False) ? value.GetBoolean() : null;

    private static DateTimeOffset? ReadDateTimeOffset(JsonElement root, string name) =>
        ReadString(root, name) is { } value && DateTimeOffset.TryParse(value, out var parsed) ? parsed : null;

    private static TariffPurchase? TryReadTariffPurchase(JsonElement root)
    {
        if (ReadString(root, "id") is not { } id ||
            ReadString(root, "plan_id") is not { } planId ||
            ReadString(root, "status") is not { } status ||
            !ReadDateTimeOffset(root, "purchased_at").HasValue)
            return null;
        return new TariffPurchase(id, planId, ReadString(root, "plan_name") ?? "—", status,
            ReadInt64(root, "price_kopecks") ?? 0, ReadDateTimeOffset(root, "purchased_at")!.Value,
            ReadDateTimeOffset(root, "activated_at"), ReadString(root, "subscription_id"));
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
