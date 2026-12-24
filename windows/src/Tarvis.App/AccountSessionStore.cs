using System.Security.Cryptography;
using System.Text;

namespace Tarvis.App;

/// <summary>
/// Stores only the short-lived account access token, encrypted for the current
/// Windows user. Passwords are never accepted or persisted by this class.
/// </summary>
internal sealed class AccountSessionStore
{
    private static readonly byte[] Entropy = Encoding.UTF8.GetBytes("AlexHost31.AccountSession.v1");
    private readonly string path;

    internal AccountSessionStore(string? storagePath = null)
    {
        path = storagePath ?? Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            "AlexHost31", "account-session.bin");
    }

    internal string? ReadAccessToken()
    {
        try
        {
            if (!File.Exists(path)) return null;
            byte[] encrypted = File.ReadAllBytes(path);
            byte[] clear = ProtectedData.Unprotect(encrypted, Entropy, DataProtectionScope.CurrentUser);
            string token = Encoding.UTF8.GetString(clear);
            CryptographicOperations.ZeroMemory(clear);
            return string.IsNullOrWhiteSpace(token) ? null : token;
        }
        catch (Exception error) when (error is IOException or UnauthorizedAccessException or
                                      CryptographicException or ArgumentException)
        {
            Clear();
            return null;
        }
    }

    internal void WriteAccessToken(string token)
    {
        if (string.IsNullOrWhiteSpace(token)) throw new ArgumentException("Токен не может быть пустым.", nameof(token));
        byte[] clear = Encoding.UTF8.GetBytes(token);
        byte[] encrypted;
        try { encrypted = ProtectedData.Protect(clear, Entropy, DataProtectionScope.CurrentUser); }
        finally { CryptographicOperations.ZeroMemory(clear); }

        string? directory = Path.GetDirectoryName(path);
        if (string.IsNullOrEmpty(directory)) throw new IOException("Не удалось определить каталог сессии.");
        Directory.CreateDirectory(directory);
        string temporary = path + "." + Guid.NewGuid().ToString("N") + ".tmp";
        try
        {
            using (var stream = new FileStream(temporary, FileMode.CreateNew, FileAccess.Write, FileShare.None,
                       4096, FileOptions.WriteThrough))
            {
                stream.Write(encrypted);
                stream.Flush(flushToDisk: true);
            }
            File.Move(temporary, path, overwrite: true);
        }
        finally
        {
            CryptographicOperations.ZeroMemory(encrypted);
            try { if (File.Exists(temporary)) File.Delete(temporary); } catch (IOException) { }
        }
    }

    internal void Clear()
    {
        try { if (File.Exists(path)) File.Delete(path); }
        catch (IOException) { }
        catch (UnauthorizedAccessException) { }
    }
}
