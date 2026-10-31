/**
 * SYNTHETIC demo content for the fake core. Nothing here is a real policy, document or customer;
 * it exists so the chat surface can be reviewed without real data.
 */
import type { CitationLocator } from "../../features/chat/contract.ts";
import type { FilePreview, PreviewBlock } from "../../lib/ragx/types.ts";

export const KB = { id: "kb-chinh-sach", name: "Chính sách nội bộ" } as const;

export const DOC_2026 = "doc-hoan-tien-2026";
export const DOC_2024 = "doc-hoan-tien-2024";

type SourceBlock = { id: string; kind: "heading" | "paragraph"; text: string };
const file2026 = "chinh-sach-hoan-tien-2026.pdf";
const file2024 = "chinh-sach-hoan-tien-2024.pdf";

function makePreview(fileId: string, pageCount: number, page: number, blocks: SourceBlock[]): FilePreview {
  return {
    fileId,
    version: 1,
    provider: "local",
    pageCount,
    blocks: blocks.map((block): PreviewBlock => ({
      blockId: block.id,
      nodeId: `n-${fileId}`,
      type: block.kind === "heading" ? "heading" : "text",
      text: block.text,
      locator: { kind: "pdf_bbox", page },
    })),
  };
}

export const previews: Record<string, FilePreview> = {
  [DOC_2026]: makePreview(DOC_2026, 12, 3, [
    { id: "b0", kind: "heading", text: "Điều 2. Điều kiện hoàn tiền" },
    {
      id: "b1",
      kind: "paragraph",
      text: "2.1 Khách hàng có quyền yêu cầu hoàn tiền trong vòng 14 (mười bốn) ngày kể từ ngày nhận hàng, căn cứ theo thời điểm giao hàng thành công ghi nhận trên hệ thống vận chuyển.",
    },
    {
      id: "b3",
      kind: "paragraph",
      text: "2.2 Chứng từ hợp lệ gồm hoá đơn điện tử hoặc mã đơn hàng còn hiệu lực; không yêu cầu bản giấy.",
    },
    {
      id: "b4",
      kind: "paragraph",
      text: "2.3 Đơn hàng giao quốc tế chịu phí xử lý bằng 5% giá trị đơn, tối thiểu 50.000 đồng.",
    },
    {
      id: "b6",
      kind: "paragraph",
      text: "2.4 Thời gian xử lý hoàn tiền tối đa 7 ngày làm việc kể từ khi yêu cầu được chấp thuận.",
    },
    {
      id: "b5",
      kind: "paragraph",
      text: "2.5 Sản phẩm lỗi do nhà sản xuất được đổi mới hoặc hoàn tiền 100% không phụ thuộc thời hạn tại mục 2.1.",
    },
  ]),
  [DOC_2024]: makePreview(DOC_2024, 9, 5, [
    { id: "c0", kind: "heading", text: "Điều 4. Hoàn tiền" },
    {
      id: "c1",
      kind: "paragraph",
      text: "4.1 Khách hàng được yêu cầu hoàn tiền trong vòng 30 (ba mươi) ngày kể từ ngày mua, kèm hoá đơn giấy bản gốc do cửa hàng phát hành.",
    },
    {
      id: "c2",
      kind: "paragraph",
      text: "4.2 Đơn hàng quốc tế được xử lý như đơn trong nước, không phát sinh phí.",
    },
    { id: "c3", kind: "paragraph", text: "4.3 Tiền hoàn được chuyển về phương thức thanh toán ban đầu." },
  ]),
};

type Citation = {
  sourceId: string;
  documentId: string;
  fileName: string;
  title: string;
  locator: CitationLocator;
};

function citation(
  n: number,
  fileId: string,
  fileName: string,
  page: number,
  blockId: string,
  section: string,
  score: number,
): Citation {
  return {
    sourceId: `S${n}`,
    documentId: fileId,
    fileName,
    title: section,
    locator: {
      fileId,
      kbId: KB.id,
      fileName,
      fileVersion: 1,
      kbName: KB.name,
      section: [section],
      pageStart: page,
      pageEnd: page,
      blockIds: [blockId],
      score,
      locators: [{ kind: "pdf_bbox", page }],
    },
  };
}

export const citations: Citation[] = [
  citation(1, DOC_2026, file2026, 3, "b1", "§2.1", 0.91),
  citation(2, DOC_2024, file2024, 5, "c1", "§4.1", 0.87),
  citation(3, DOC_2026, file2026, 3, "b3", "§2.2", 0.84),
  citation(4, DOC_2026, file2026, 3, "b4", "§2.3", 0.82),
  citation(5, DOC_2026, file2026, 3, "b5", "§2.5", 0.79),
];

export const refundScript = {
  question:
    "Chính sách hoàn tiền 2026 thay đổi gì so với bản 2024? Sau đó tạo issue trên Linear để đội CS cập nhật FAQ.",
  reasoningPlan:
    "Cần so sánh hai phiên bản chính sách, nên phải tìm cả bản 2024 lẫn 2026 trong KB Chính sách nội bộ trước khi trả lời.",
  kbQuery: "thời hạn, chứng từ, phí hoàn tiền 2024 vs 2026",
  readSection: { nodeId: "n-2-1", section: "§4 Hoàn tiền", fileName: file2024 },
  /** The one claim the mock's citation check doubts (O4): a sentence of the answer that cites [3]. */
  flaggedClaim: "Hoá đơn điện tử hoặc mã đơn hàng thay cho hoá đơn giấy",
  /** The answer written again after the flag above (M6 measure 4): the unsupported claim is dropped. */
  regenerated: "Bản 2026 rút ngắn thời hạn hoàn tiền và thêm phí xử lý cho đơn quốc tế [1].",
  reasoningCompose:
    "Đủ bằng chứng cho ba điều khoản thay đổi: thời hạn, chứng từ, phí quốc tế. Sẽ trình bày dạng bảng, rồi gọi Linear để tạo issue cho đội CS.",
  answer: [
    "Bản 2026 siết điều kiện hoàn tiền ở ba điểm: rút ngắn thời hạn, bỏ hoá đơn giấy và thêm phí xử lý cho đơn quốc tế.",
    "",
    "| Điều khoản | 2024 | 2026 |",
    "|---|---|---|",
    "| Thời hạn yêu cầu | 30 ngày [2] | **14 ngày** kể từ ngày nhận [1] |",
    "| Chứng từ | Hoá đơn giấy [2] | Hoá đơn điện tử / mã đơn [3] |",
    "| Phí quốc tế | Không có [2] | **5%**, tối thiểu 50.000đ [4] |",
    "",
    "Hàng lỗi do nhà sản xuất vẫn được đổi mới hoặc hoàn tiền 100%, không phụ thuộc thời hạn [5.1].",
  ].join("\n"),
  linear: {
    source: "Linear",
    title: "Tạo issue",
    input: {
      team: "CS-Support",
      title: "Cập nhật FAQ theo chính sách hoàn tiền 2026",
      labels: ["faq", "policy"],
    },
    output: { issue: "CS-214", url: "https://linear.app/example/issue/CS-214" },
  },
  afterApproval: "Đã tạo issue **CS-214** cho đội CS-Support để cập nhật FAQ.",
  afterDenial: "Mình đã bỏ qua bước tạo issue trên Linear theo lựa chọn của bạn.",
} as const;
