import io.netty.buffer.ByteBuf;
import io.netty.buffer.Unpooled;
import java.lang.reflect.Field;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.Executor;
import java.util.concurrent.ForkJoinPool;
import java.util.stream.Stream;
import net.minecraft.SharedConstants;
import net.minecraft.core.HolderLookup;
import net.minecraft.core.LayeredRegistryAccess;
import net.minecraft.core.Registry;
import net.minecraft.core.RegistryAccess;
import net.minecraft.network.ProtocolInfo;
import net.minecraft.network.RegistryFriendlyByteBuf;
import net.minecraft.network.protocol.Packet;
import net.minecraft.network.protocol.configuration.ConfigurationProtocols;
import net.minecraft.network.protocol.game.GameProtocols;
import net.minecraft.resources.RegistryDataLoader;
import net.minecraft.commands.Commands;
import net.minecraft.server.Bootstrap;
import net.minecraft.server.ReloadableServerResources;
import net.minecraft.server.permissions.PermissionSet;
import net.minecraft.world.flag.FeatureFlags;
import net.minecraft.server.RegistryLayer;
import net.minecraft.server.packs.PackType;
import net.minecraft.server.packs.repository.PackRepository;
import net.minecraft.server.packs.repository.ServerPacksSource;
import net.minecraft.server.packs.resources.MultiPackResourceManager;
import net.minecraft.tags.TagLoader;

/**
 * DecodeCheck decodes captured clientbound packets with the real codecs of the server jar it runs
 * against, the way that version's client reads them, and reports every packet that fails to
 * decode or leaves bytes unread.
 *
 * <pre>
 * java -cp server.jar:libs/*:BUILD DecodeCheck [-v] FILE...
 * </pre>
 *
 * A file has one packet per line: {@code PHASE PACKET HEX [LABEL...]}. PHASE is configuration or
 * play; PACKET a packet name (minecraft:respawn) or {@code #ID} (the numeric id); HEX the body
 * without the packet id. {@code protocol N} lines check that the jar speaks protocol N; lines
 * starting with # are comments. Registries are vanilla's (built-in and data-driven, loaded from the
 * jar's own data pack), so registry ids are those of an unmodified server.
 *
 * Built against the jar at runtime by run.sh; nothing of Minecraft is kept in the repository.
 */
public class DecodeCheck {
	public static void main(String[] args) throws Exception {
		boolean verbose = false;
		List<String> files = new ArrayList<>();
		for (String a : args) {
			if (a.equals("-v")) verbose = true;
			else files.add(a);
		}
		if (files.isEmpty()) {
			System.err.println("usage: DecodeCheck [-v] FILE...");
			System.exit(2);
		}
		SharedConstants.tryDetectVersion();
		Bootstrap.bootStrap();
		int protocol = SharedConstants.getProtocolVersion();
		RegistryAccess access = registries();
		Map<String, ProtocolInfo<?>> infos = new HashMap<>();
		infos.put("play", GameProtocols.CLIENTBOUND_TEMPLATE.bind(RegistryFriendlyByteBuf.decorator(access)));
		infos.put("configuration", ConfigurationProtocols.CLIENTBOUND);
		Map<String, Map<String, Integer>> ids = new HashMap<>();
		ids.put("play", ids(GameProtocols.CLIENTBOUND_TEMPLATE.details()));
		ids.put("configuration", ids(ConfigurationProtocols.CLIENTBOUND_TEMPLATE.details()));

		int n = 0, bad = 0;
		for (String file : files) {
			int line = 0;
			for (String raw : Files.readAllLines(Path.of(file))) {
				line++;
				String l = raw.strip();
				if (l.isEmpty() || l.startsWith("#")) continue;
				String[] f = l.split("\\s+", 4);
				String where = file + ":" + line + (f.length > 3 ? " (" + f[3] + ")" : "");
				if (f[0].equals("protocol")) {
					if (Integer.parseInt(f[1]) != protocol) {
						System.out.println("FAIL " + where + ": file is for protocol " + f[1] + ", the jar speaks " + protocol);
						bad++;
					}
					continue;
				}
				n++;
				ProtocolInfo<?> info = infos.get(f[0]);
				if (info == null || f.length < 3) {
					System.out.println("FAIL " + where + ": bad line");
					bad++;
					continue;
				}
				Integer id = f[1].startsWith("#") ? Integer.valueOf(f[1].substring(1)) : ids.get(f[0]).get(f[1].contains(":") ? f[1] : "minecraft:" + f[1]);
				if (id == null) {
					System.out.println("FAIL " + where + ": " + f[0] + " has no clientbound packet " + f[1] + " in protocol " + protocol);
					bad++;
					continue;
				}
				ByteBuf buf = Unpooled.buffer();
				writeVarInt(buf, id);
				buf.writeBytes(java.util.HexFormat.of().parseHex(f[2]));
				try {
					@SuppressWarnings("unchecked")
					Packet<?> p = ((ProtocolInfo<?>) info).codec().decode(buf);
					if (buf.isReadable()) {
						System.out.println("FAIL " + where + ": " + f[1] + " decoded with " + buf.readableBytes() + " bytes left: " + brief(p));
						bad++;
					} else if (verbose) {
						System.out.println("ok   " + where + ": " + brief(p));
					}
				} catch (Throwable e) {
					bad++;
					StringBuilder sb = new StringBuilder(e.toString());
					for (Throwable c = e.getCause(); c != null; c = c.getCause()) sb.append(" <- ").append(c);
					System.out.println("FAIL " + where + ": " + f[1] + ": " + sb);
				}
			}
		}
		System.out.println("protocol " + protocol + ": " + n + " packets, " + bad + " failed");
		System.exit(bad == 0 ? 0 : 1);
	}

	static Map<String, Integer> ids(ProtocolInfo.Details d) {
		Map<String, Integer> m = new HashMap<>();
		d.listPackets((type, id) -> m.put(type.id().toString(), id));
		return m;
	}

	static String brief(Object p) {
		String s = String.valueOf(p);
		return s.length() > 300 ? s.substring(0, 300) + "..." : s;
	}

	static void writeVarInt(ByteBuf b, int v) {
		while ((v & ~0x7F) != 0) {
			b.writeByte((v & 0x7F) | 0x80);
			v >>>= 7;
		}
		b.writeByte(v);
	}

	/**
	 * Vanilla's registries as a dedicated server loads them: the static layer, then the world
	 * (worldgen) and dimension registries from the jar's vanilla data pack. Names that differ
	 * between versions (WORLDGEN or WORLD) are looked up by position or reflection.
	 */
	@SuppressWarnings("unchecked")
	static RegistryAccess registries() throws Exception {
		PackRepository repo = ServerPacksSource.createVanillaTrustedRepository();
		repo.reload();
		repo.setSelected(List.of("vanilla"));
		MultiPackResourceManager rm = new MultiPackResourceManager(PackType.SERVER_DATA, repo.openAllSelected());
		LayeredRegistryAccess<RegistryLayer> layers = RegistryLayer.createRegistryAccess();
		RegistryLayer world = RegistryLayer.values()[1], dims = RegistryLayer.DIMENSIONS;
		Executor direct = Runnable::run;
		// as WorldLoader.load: static tags first, then the world and dimension registries
		List<Registry.PendingTags<?>> staticTags = TagLoader.loadTagsForExistingRegistries(rm, layers.getLayer(RegistryLayer.STATIC));
		List<HolderLookup.RegistryLookup<?>> worldContext = TagLoader.buildUpdatedLookups(layers.getAccessForLoading(world), staticTags);
		List<RegistryDataLoader.RegistryData<?>> worldData = (List<RegistryDataLoader.RegistryData<?>>) staticField(RegistryDataLoader.class, "WORLDGEN_REGISTRIES", "WORLD_REGISTRIES");
		RegistryAccess.Frozen loaded = RegistryDataLoader.load(rm, worldContext, worldData, direct).get();
		List<HolderLookup.RegistryLookup<?>> dimContext = Stream.concat(worldContext.stream(), loaded.listRegistries()).toList();
		RegistryAccess.Frozen loadedDims = RegistryDataLoader.load(rm, dimContext, RegistryDataLoader.DIMENSION_REGISTRIES, direct).get();
		layers = layers.replaceFrom(world, loaded).replaceFrom(dims, loadedDims);
		// item components and static tags (holder sets by tag) are bound by a data reload
		ReloadableServerResources.loadResources(rm, layers, staticTags, FeatureFlags.DEFAULT_FLAGS,
			Commands.CommandSelection.DEDICATED, PermissionSet.ALL_PERMISSIONS, ForkJoinPool.commonPool(), direct)
			.get().updateComponentsAndStaticRegistryTags();
		return layers.compositeAccess();
	}

	static Object staticField(Class<?> c, String... names) throws Exception {
		for (String n : names) {
			try {
				Field f = c.getField(n);
				return f.get(null);
			} catch (NoSuchFieldException e) {
				// next name
			}
		}
		throw new NoSuchFieldException(String.join("/", names));
	}
}
