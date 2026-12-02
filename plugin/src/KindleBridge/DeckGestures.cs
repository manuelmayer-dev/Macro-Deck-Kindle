using MacroDeck.Sdk.Decks;

namespace KindleBridge;

// The Companion app's deck gestures: one finger moves among sibling folders or up and down the tree,
// two fingers step through profiles. The direction names the way the finger travelled.
public static class DeckGestures
{
	public static string? FolderTarget(
		IReadOnlyList<DeckFolder> folders,
		string currentFolderId,
		string direction,
		IReadOnlyList<string> history)
	{
		var folder = folders.FirstOrDefault(candidate => candidate.Id == currentFolderId);
		if (folder is null)
		{
			return null;
		}

		switch (direction)
		{
			case "left":
			case "right":
				// Dragging left pulls in the next sibling, dragging right the previous one; no wrap, so the
				// reader can tell where the row of folders ends.
				var siblings = Ordered(folders.Where(candidate => candidate.ParentId == folder.ParentId
					&& candidate.ProfileId == folder.ProfileId));
				var at = siblings.FindIndex(candidate => candidate.Id == folder.Id);
				var next = direction == "left" ? at + 1 : at - 1;
				return next >= 0 && next < siblings.Count ? siblings[next].Id : null;
			case "down":
				return folder.ParentId is { } parent && folders.Any(candidate => candidate.Id == parent)
					? parent
					: null;
			case "up":
				// Going down undoes going up: the child the reader came from, otherwise the first child.
				var children = Ordered(folders.Where(candidate => candidate.ParentId == folder.Id));
				var visited = history.LastOrDefault(id => children.Any(child => child.Id == id));
				return visited ?? children.FirstOrDefault()?.Id;
			default:
				return null;
		}
	}

	public static string? ProfileTarget(IReadOnlyList<DeckProfile> profiles, string currentProfileId, string direction)
	{
		if (profiles.Count < 2 || direction is not ("left" or "right"))
		{
			return null;
		}

		var at = profiles.ToList().FindIndex(profile => profile.Id == currentProfileId);
		var step = direction == "left" ? 1 : -1;
		var next = ((at < 0 ? 0 : at) + step + profiles.Count) % profiles.Count;
		return profiles[next].Id;
	}

	private static List<DeckFolder> Ordered(IEnumerable<DeckFolder> folders)
	{
		return folders
			.OrderBy(folder => folder.Order ?? int.MaxValue)
			.ThenBy(folder => folder.Id, StringComparer.Ordinal)
			.ToList();
	}
}
