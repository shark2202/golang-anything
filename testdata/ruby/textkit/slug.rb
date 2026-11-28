module TextKit
  module_function

  # @param text [String]
  # @param max_length [Integer]
  # @return [String]
  def slugify(text, max_length = 42)
    out = +""
    last_dash = false
    text.downcase.each_char do |ch|
      if ch.match?(/[\p{L}\p{N}]/)
        out << ch
        last_dash = false
      elsif !last_dash
        out << "-"
        last_dash = true
      end
    end
    slug = out.gsub(/\A-+|-+\z/, "")
    if slug.length > max_length
      slug = (slug[0, max_length] || "").sub(/-+\z/, "")
    end
    slug
  end

  # @param text [String]
  # @return [Integer]
  def word_count(text)
    text.split.length
  end

  # @param text [String]
  # @param limit [Integer]
  # @return [String]
  def truncate(text, limit)
    raise ArgumentError, "limit must not be negative" if limit < 0
    return text if text.length <= limit
    text[0, limit] + "..."
  end
end
