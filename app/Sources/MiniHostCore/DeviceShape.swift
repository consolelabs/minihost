/// The drawing of a device as plain numbers. `sign()` in docs/design/device_signs.py is the one source: change it there first.
/// DeviceShapeTests compares both, so the two cannot differ.
public struct DeviceShape: Equatable, Sendable {
    /// `any`: nobody knows yet what it is.
    public enum Sign: String, CaseIterable, Sendable { case mini, ai, pc, lab, nas, book, router, mesh, hub, ups, vps, tv, board, any, phone, tablet, speaker, light, plug, fan, camera, printer, game, robot, ac }
    /// Of the dot beside the word. No drawing has a light.
    public enum Light: String, CaseIterable, Sendable { case up, busy, warn, off }

    public struct Ink: Equatable, Sendable {
        public let light, dark: UInt32
        /// In the dark theme a light one loses 38% of its light, a dark one stays.
        init(_ hex: UInt32) {
            let parts = [hex >> 16, hex >> 8 & 0xFF, hex & 0xFF]
            (light, dark) = (hex, parts.reduce(0, +) > 432 ? parts.reduce(0) { $0 << 8 | $1 * 62 / 100 } : hex)
        }
    }

    public enum Form: Equatable, Sendable {
        case rect(x: Double, y: Double, w: Double, h: Double, r: Double)
        case circle(x: Double, y: Double, r: Double)
        /// Always closed. The first step is its start, two numbers are a line, six are a curve: its two control points and its end.
        case path([[Double]])
        /// The question mark: its middle, the line that it stands on, its size.
        case mark(x: Double, y: Double, size: Double)
    }

    public struct Part: Equatable, Sendable {
        public let form: Form
        /// One, or two from its top to its bottom.
        public let ink: [Ink]
        public let alpha: Double
        /// 0 is a filled shape.
        public let line: Double, dash: [Double]
    }

    /// In a holder of its own size. A Wi-Fi point is the router, drawn smaller, and a cluster three servers, drawn smaller.
    public let width, height, zoom: Double
    /// From the back to the front.
    public let parts: [Part]

    /// The scale that fits it into a holder. A Wi-Fi point stays smaller than a router there too.
    public func fit(_ w: Double, _ h: Double) -> Double { min(w / width, h / height) * zoom }

    public init(_ sign: Sign) {
        var parts: [Part] = []
        func add(_ form: Form, _ ink: [UInt32], _ alpha: Double = 1, line: Double = 0, dash: [Double] = []) { parts.append(Part(form: form, ink: ink.map(Ink.init), alpha: alpha, line: line, dash: dash)) }
        func box(_ x: Double, _ y: Double, _ w: Double, _ h: Double, _ r: Double, _ ink: UInt32..., alpha: Double = 1, line: Double = 0, dash: [Double] = []) { add(.rect(x: x, y: y, w: w, h: h, r: r), ink, alpha, line: line, dash: dash) }
        func dot(_ x: Double, _ y: Double, _ r: Double, _ ink: UInt32..., line: Double = 0) { add(.circle(x: x, y: y, r: r), ink, line: line) }
        func way(_ ink: [UInt32], alpha: Double = 1, _ steps: [[Double]]) { add(.path(steps), ink, alpha) }
        /// Of the part before it.
        func edge() { add(parts[parts.count - 1].form, [0], 0.16, line: 0.75) }

        zoom = sign == .mesh ? 0.72 : sign == .lab ? 0.8 : 1
        let size: (Double, Double)
        switch sign {
        case .mini:
            size = (92, 40)
            box(15, 35, 62, 3.6, 1.6, 0xA9ABAF)
            box(0.5, 0.5, 91, 35, 6.5, 0xF4F4F5, 0xD6D7DA); edge()
            box(7, 1.4, 78, 1, 0.5, 0xFFFFFF, alpha: 0.9)
            box(17, 19.2, 9, 3.2, 1.6, 0x3B3C3F)
            box(31, 19.2, 9, 3.2, 1.6, 0x3B3C3F)
            dot(75, 20.8, 2, 0x3B3C3F)
            dot(65.5, 20.8, 1, 0xFFFFFF); dot(65.5, 20.8, 1, 0x8D8F93, line: 0.5)
        case .book:
            size = (128, 78)
            box(12, 0.5, 104, 70, 5.5, 0x4A4C51)
            box(14.2, 2.7, 99.6, 65, 3.6, 0xCFE2FB, 0x8DB7EE)
            way([0xFFFFFF], alpha: 0.28, [[14.6, 50], [38, 37, 62, 58, 84, 47], [106, 36, 108, 40, 113.4, 42], [113.4, 64], [113.4, 65.767, 111.967, 67.2, 110.2, 67.2], [17.8, 67.2], [16.033, 67.2, 14.6, 65.767, 14.6, 64]])
            way([0x4A4C51], [[57, 3], [71, 3], [71, 5.6], [71, 6.594, 70.194, 7.4, 69.2, 7.4], [58.8, 7.4], [57.806, 7.4, 57, 6.594, 57, 5.6]])
            way([0xECEDEE, 0xC3C5C9], [[0.6, 70.6], [127.4, 70.6], [127.4, 72.6], [127.4, 75.4, 124.5, 76.6, 121, 76.6], [7, 76.6], [3.5, 76.6, 0.6, 75.4, 0.6, 72.6]]); edge()
            way([0xA4A6AB], [[53, 70.6], [75, 70.6], [74.896, 71.847, 73.851, 72.804, 72.6, 72.8], [55.4, 72.8], [54.149, 72.804, 53.104, 71.847, 53, 70.6]])
        case .router, .mesh:
            size = (53, 49)
            box(9, 45.5, 35, 2.6, 1.3, 0xB9BBBF)
            box(0.5, 0.5, 52, 45.5, 9, 0xFFFFFF, 0xE3E4E6); edge()
            for i in 0 ..< 11 { box(9 + Double(i) * 3.4, 6.5, 1.1, 11.5, 0.55, 0xC3C5C9) }
            box(22, 37.6, 9, 1.8, 0.9, 0xFFFFFF); box(22, 37.6, 9, 1.8, 0.9, 0xA9ABAF, line: 0.5)
        case .vps, .lab: // a cluster is three of them, one on the other
            let rows: [Double] = sign == .lab ? [0, 24, 48] : [0]
            size = (128, rows[rows.count - 1] + 22)
            for y in rows {
                box(0.5, y + 0.5, 127, 21, 2.6, 0xE6E7E9, 0xC6C8CC); edge()
                box(3.5, y + 1, 121, 0.9, 0.4, 0xFFFFFF, alpha: 0.8)
                dot(6.4, y + 11, 1.5, 0x9A9DA2); dot(121.6, y + 11, 1.5, 0x9A9DA2)
                for i in 0 ..< 4 { box(13 + Double(i) * 17, y + 4.4, 15, 13, 1.4, 0xA9ACB1); box(15.5 + Double(i) * 17, y + 13.6, 10, 1.3, 0.6, 0xE9EAEC) }
                for i in 0 ..< 18 { dot(87 + Double(i / 3) * 4.3, y + 6.6 + Double(i % 3) * 4.3, 1.05, 0x8E9196) }
            }
        case .nas:
            size = (68, 62)
            box(8, 58, 52, 3, 1.4, 0xB2B4B8)
            box(0.5, 0.5, 67, 58, 5, 0xF1F2F3, 0xD2D4D7); edge()
            for i in 0 ..< 4 { box(7 + Double(i) * 14, 8, 12, 38, 1.6, 0xB4B7BC); box(9 + Double(i) * 14, 40, 8, 1.6, 0.8, 0xEDEEEF) }
            box(7, 50.6, 10, 2, 1, 0xA3A6AB)
        case .pc, .ai:
            size = (40, 76)
            box(5, 72.4, 7, 3, 1, 0xA9ABAF); box(28, 72.4, 7, 3, 1, 0xA9ABAF)
            box(0.5, 0.5, 39, 72, 4.5, 0xECEDEE, 0xCDCFD3); edge()
            box(7, 7, 26, 4, 1.4, 0xBABDC2)
            dot(20, 18, 2.6, 0x9A9DA2, line: 1.1)
            for i in 0 ..< 9 { box(7, 26 + Double(i) * 4.4, 26, 1.5, 0.7, 0xAEB1B6) }
        case .board:
            size = (70, 30)
            box(0.5, 20, 69, 5, 1.6, 0x8FC2A0); edge()
            box(4, 8, 15, 12, 1.2, 0xD3D5D8); edge()
            box(22, 8, 15, 12, 1.2, 0xD3D5D8); edge()
            box(41, 7, 17, 13, 1.2, 0xC5C8CC); edge()
            box(6, 11, 11, 3, 0, 0x8D9095); box(24, 11, 11, 3, 0, 0x8D9095); box(45, 11, 9, 6, 0.8, 0x8D9095)
            box(8, 25, 4, 4, 0, 0xB2B4B8); box(58, 25, 4, 4, 0, 0xB2B4B8)
        case .ups:
            size = (38, 64)
            box(0.5, 0.5, 37, 62, 4, 0xD9DBDE, 0xB9BCC1); edge()
            box(7, 8, 24, 13, 2, 0x8D9095)
            dot(19, 31, 3.4, 0x85888D, line: 1.2)
            box(7, 44, 24, 1.4, 0, 0xA3A6AB); box(7, 49, 24, 1.4, 0, 0xA3A6AB)
        case .tv:
            size = (96, 62)
            box(0.5, 0.5, 95, 55, 2.6, 0x4A4C51)
            box(2.4, 2.4, 91.2, 51, 1.2, 0x7B7E85, 0x5F6268)
            way([0x8D8F93], [[22, 55.5], [17, 61.1], [19.4, 61.1], [24.8, 55.5]]); way([0x8D8F93], [[74, 55.5], [79, 61.1], [76.6, 61.1], [71.2, 55.5]])
        case .hub:
            size = (42, 42)
            dot(21, 21, 20.4, 0xFFFFFF, 0xE4E5E7); edge()
            dot(21, 21, 14.6, 0xD2D4D7, line: 1.6); dot(21, 21, 2, 0xC3C5C9)
        case .phone:
            size = (34, 34)
            box(10, 3, 14, 28, 3.4, 0x5B5E64)
            box(11.4, 4.4, 11.2, 25.2, 2.2, 0xB9D3F6)
            box(15, 5.6, 4, 1.3, 0.6, 0x5B5E64)
        case .tablet:
            size = (34, 34)
            box(6, 4, 22, 27, 2.8, 0x5B5E64)
            box(7.8, 5.8, 18.4, 23.4, 1.4, 0xB9D3F6)
        case .speaker:
            size = (34, 34)
            box(9.5, 5, 15, 24, 6, 0xF4F4F5, 0xD6D7DA); edge()
            dot(17, 20, 4.4, 0xC9CBCF)
            dot(17, 11, 1.8, 0xC9CBCF)
        case .light:
            size = (34, 34)
            way([0xFBE7B4], [[17, 4.5], [20.52, 4.46, 23.65, 6.74, 24.71, 10.1], [25.77, 13.45, 24.51, 17.11, 21.6, 19.1], [20.7, 19.8, 20.4, 20.6, 20.4, 21.7], [13.6, 21.7], [13.6, 20.6, 13.3, 19.8, 12.4, 19.1], [9.49, 17.11, 8.23, 13.45, 9.29, 10.1], [10.35, 6.74, 13.48, 4.46, 17, 4.5]]); edge()
            box(13.6, 22.6, 6.8, 5.4, 1.6, 0xB4B7BC)
        case .plug:
            size = (34, 34)
            box(6.5, 6.5, 21, 21, 6, 0xF4F4F5, 0xD6D7DA); edge()
            dot(17, 17, 6.6, 0xDADCDF)
            dot(14.4, 17, 1.2, 0x8D9095)
            dot(19.6, 17, 1.2, 0x8D9095)
        case .fan:
            size = (34, 34)
            box(15.8, 23, 2.4, 6, 0, 0xB4B7BC)
            box(10.5, 28.4, 13, 2.4, 1.2, 0xB4B7BC)
            dot(17, 13.5, 10.5, 0xF4F4F5, 0xD6D7DA); edge()
            way([0xB4B7BC], [[17, 12.4], [14.2, 10.6, 13.4, 6.4, 16.2, 5.2], [19.4, 4.6, 20.2, 8.8, 17, 12.4]])
            way([0xB4B7BC], [[17.95, 14.05], [20.91, 12.53, 24.95, 13.93, 24.59, 16.96], [23.51, 20.03, 19.47, 18.62, 17.95, 14.05]])
            way([0xB4B7BC], [[16.05, 14.05], [15.89, 17.37, 12.65, 20.17, 10.21, 18.34], [8.09, 15.87, 11.33, 13.08, 16.05, 14.05]])
            dot(17, 13.5, 1.8, 0x8D9095)
        case .camera:
            size = (34, 34)
            way([0xCFD1D5], [[12, 28], [22, 28], [20, 23.4], [14, 23.4]]); edge()
            dot(17, 14, 9.4, 0xF4F4F5, 0xD6D7DA); edge()
            dot(17, 14, 5.2, 0x5B5E64)
            dot(17, 14, 2.2, 0x9FC0EF)
        case .printer:
            size = (34, 34)
            box(9, 5, 16, 8, 1, 0xFFFFFF); edge()
            box(4.5, 12, 25, 12, 2.6, 0xF4F4F5, 0xD6D7DA); edge()
            box(9, 19, 16, 9.4, 1, 0xFFFFFF); edge()
        case .game:
            size = (34, 34)
            way([0xF4F4F5, 0xD6D7DA], [[9, 10], [25, 10], [27.24, 10.01, 29.34, 11.1, 30.64, 12.92], [31.95, 14.74, 32.3, 17.07, 31.6, 19.2], [30.4, 23.4], [30.07, 24.46, 29.19, 25.25, 28.1, 25.46], [27.01, 25.67, 25.9, 25.26, 25.2, 24.4], [23, 21.6], [11, 21.6], [8.8, 24.4], [8.1, 25.26, 6.99, 25.67, 5.9, 25.46], [4.81, 25.25, 3.93, 24.46, 3.6, 23.4], [2.4, 19.2], [1.7, 17.07, 2.05, 14.74, 3.36, 12.92], [4.66, 11.1, 6.76, 10.01, 9, 10]]); edge()
            box(8.4, 15.1, 4.4, 1.4, 0, 0x8D9095)
            box(9.9, 13.6, 1.4, 4.4, 0, 0x8D9095)
            dot(22, 14.6, 1.2, 0x8D9095)
            dot(24.6, 17, 1.2, 0x8D9095)
        case .robot:
            size = (34, 34)
            dot(17, 17, 12, 0xF4F4F5, 0xD6D7DA); edge()
            dot(17, 13.4, 3.6, 0xC9CBCF)
            way([0x8D9095], [[7, 20.9], [9.63, 23.59, 13.24, 25.1, 17, 25.1], [20.76, 25.1, 24.37, 23.59, 27, 20.9], [27, 22.1], [24.37, 24.79, 20.76, 26.3, 17, 26.3], [13.24, 26.3, 9.63, 24.79, 7, 22.1]])
        case .ac:
            size = (34, 34)
            box(3, 9, 28, 12, 3, 0xF4F4F5, 0xD6D7DA); edge()
            box(7, 16.9, 20, 1.4, 0, 0xB4B7BC)
            box(9.3, 23.3, 1.4, 3.8, 0.7, 0xA9C6F0)
            box(16.3, 23.3, 1.4, 4.8, 0.7, 0xA9C6F0)
            box(23.3, 23.3, 1.4, 3.8, 0.7, 0xA9C6F0)
        case .any:
            size = (40, 30)
            box(0.8, 0.8, 38.4, 28.4, 6, 0xB4B6BA, line: 1.3, dash: [3.2, 3])
            add(.mark(x: 20, y: 20.2, size: 14), [0x8D8F93])
        }
        self.parts = parts
        (width, height) = (size.0 * zoom, size.1 * zoom)
    }
}
