using MacroDeck.Sdk.Decks;
using NUnit.Framework;

namespace KindleBridge.Tests;

[TestFixture]
public sealed class DeckGesturesTests
{
	// root
	// ├── a (order 0) ── a1, a2
	// ├── b (order 1)
	// └── c (order 2)
	private static readonly DeckFolder[] _folders =
	[
		Folder("root", null, 0),
		Folder("a", "root", 0),
		Folder("b", "root", 1),
		Folder("c", "root", 2),
		Folder("a1", "a", 0),
		Folder("a2", "a", 1)
	];

	[TestCase("b", "left", "c")]
	[TestCase("b", "right", "a")]
	[TestCase("c", "left", null)]
	[TestCase("a", "right", null)]
	public void A_sideways_swipe_moves_among_siblings_without_wrapping(string from, string direction, string? expected)
	{
		Assert.That(DeckGestures.FolderTarget(_folders, from, direction, []), Is.EqualTo(expected));
	}

	[Test]
	public void Swiping_down_goes_to_the_parent_and_not_above_the_root()
	{
		Assert.Multiple(() =>
		{
			Assert.That(DeckGestures.FolderTarget(_folders, "a2", "down", []), Is.EqualTo("a"));
			Assert.That(DeckGestures.FolderTarget(_folders, "root", "down", []), Is.Null);
		});
	}

	[Test]
	public void Swiping_up_returns_into_the_child_the_reader_came_from_otherwise_the_first()
	{
		Assert.Multiple(() =>
		{
			Assert.That(DeckGestures.FolderTarget(_folders, "a", "up", ["a2"]), Is.EqualTo("a2"));
			Assert.That(DeckGestures.FolderTarget(_folders, "a", "up", []), Is.EqualTo("a1"));
			Assert.That(DeckGestures.FolderTarget(_folders, "b", "up", []), Is.Null);
		});
	}

	[Test]
	public void Two_finger_swipes_step_through_profiles_and_wrap()
	{
		DeckProfile[] profiles =
		[
			new DeckProfile { Id = "p1", Label = "One" },
			new DeckProfile { Id = "p2", Label = "Two" },
			new DeckProfile { Id = "p3", Label = "Three" }
		];

		Assert.Multiple(() =>
		{
			Assert.That(DeckGestures.ProfileTarget(profiles, "p3", "left"), Is.EqualTo("p1"));
			Assert.That(DeckGestures.ProfileTarget(profiles, "p1", "right"), Is.EqualTo("p3"));
			Assert.That(DeckGestures.ProfileTarget(profiles, "p2", "up"), Is.Null);
		});
	}

	private static DeckFolder Folder(string id, string? parent, int order)
	{
		return new DeckFolder { Id = id, Label = id, ProfileId = "p1", ParentId = parent, Order = order };
	}
}
