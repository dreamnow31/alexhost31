using Tarvis.Protocol;

namespace Tarvis.Service;

internal sealed partial class TransportRuntime
{
    // A generation guard prevents races; it does not make a user's Connect
    // command automatic. Only explicit connection commands acknowledge a
    // previous uncertain Teams attempt. This permission is not stored for recovery.
    public Task ConnectAsync(StartRequest start, CancellationToken token) =>
        StartAsync(start, false, token, retryPending: true);
    public Task ConnectIfCurrentAsync(StartRequest start, RuntimeExpectation expected, IReadOnlyList<StartRequest>? fallbacks, CancellationToken token) =>
        StartAsync(start, false, token, expected, replaceCurrent: true, retryPending: true, fallbackCandidates: fallbacks);

    public Task ConnectIfCurrentAsync(StartRequest start, RuntimeExpectation expected, CancellationToken token) =>
        ConnectIfCurrentAsync(start, expected, null, token);
    public Task ConnectIfIdleAsync(StartRequest start, RuntimeExpectation expected, CancellationToken token)
    {
        if (start.ConfirmRemoteDisconnect) throw new ArgumentException("Background start cannot confirm remote disconnect");
        return StartAsync(start, false, token, expected);
    }
    public Task CheckHashesAsync(StartRequest start, CancellationToken token) => StartAsync(start, true, token);
}
